package worker

import (
	"context"
	"fmt"
	"sync"
	"time"

	"go.uber.org/zap"

	"github.com/MartsinovichDanya/pgc_brief/internal/domain"
	"github.com/MartsinovichDanya/pgc_brief/internal/repository"
)

const (
	defaultPollInterval    = 2 * time.Second
	defaultShutdownTimeout = 15 * time.Second
)

// TaskItem представляет задачу для обработки.
type TaskItem struct {
	TaskID    string
	MeetingID string
}

// ProcessingServiceInterface описывает интерфейс для обработки задач.
type ProcessingServiceInterface interface {
	ProcessMeeting(ctx context.Context, taskID string) error
}

// Pool управляет пулом воркеров для асинхронной обработки задач из PostgreSQL.
type Pool struct {
	taskQueue         chan TaskItem
	queueMu           sync.RWMutex
	closed            bool
	notifyCh          chan struct{}
	pollInterval      time.Duration
	workers           int
	processingService ProcessingServiceInterface
	taskRepo          repository.TaskRepository
	meetingTx         repository.MeetingTaskTxRepository
	logger            *zap.Logger

	pollerWg   sync.WaitGroup
	workersWg  sync.WaitGroup
	pollCtx    context.Context
	pollCancel context.CancelFunc
	workCtx    context.Context
	workCancel context.CancelFunc
}

// NewPool создаёт новый пул воркеров.
func NewPool(
	workers int,
	queueSize int,
	processingService ProcessingServiceInterface,
	taskRepo repository.TaskRepository,
	meetingTx repository.MeetingTaskTxRepository,
	logger *zap.Logger,
) *Pool {
	if workers <= 0 {
		workers = 1
	}
	if queueSize <= 0 {
		queueSize = workers
	}

	pollCtx, pollCancel := context.WithCancel(context.Background())
	workCtx, workCancel := context.WithCancel(context.Background())

	return &Pool{
		taskQueue:         make(chan TaskItem, queueSize),
		notifyCh:          make(chan struct{}, 1),
		pollInterval:      defaultPollInterval,
		workers:           workers,
		processingService: processingService,
		taskRepo:          taskRepo,
		meetingTx:         meetingTx,
		logger:            logger,
		pollCtx:           pollCtx,
		pollCancel:        pollCancel,
		workCtx:           workCtx,
		workCancel:        workCancel,
	}
}

// Start запускает воркеров и фоновый поллер задач из БД.
func (p *Pool) Start() {
	p.logger.Info("starting worker pool",
		zap.Int("workers", p.workers),
		zap.Int("queue_size", cap(p.taskQueue)),
		zap.Duration("poll_interval", p.pollInterval),
	)

	for i := 0; i < p.workers; i++ {
		p.workersWg.Add(1)
		go p.worker(i)
	}

	p.pollerWg.Add(1)
	go p.poller()
}

// Notify сигнализирует поллеру о появлении новых задач в БД (неблокирующий вызов).
func (p *Pool) Notify() {
	select {
	case p.notifyCh <- struct{}{}:
	default:
	}
}

// Submit безопасно добавляет задачу в очередь (синхронизировано с закрытием канала при Shutdown).
func (p *Pool) Submit(task TaskItem) error {
	p.queueMu.RLock()
	defer p.queueMu.RUnlock()

	if p.closed {
		return fmt.Errorf("pool is shutting down, cannot submit task")
	}

	select {
	case p.taskQueue <- task:
		p.logger.Info("task submitted to queue", zap.String("task_id", task.TaskID))
		return nil
	default:
		return fmt.Errorf("task queue is full")
	}
}

func (p *Pool) poller() {
	defer p.pollerWg.Done()

	ticker := time.NewTicker(p.pollInterval)
	defer ticker.Stop()

	p.pollAndEnqueue()

	for {
		select {
		case <-p.pollCtx.Done():
			p.logger.Info("task poller shutting down")
			return
		case <-p.notifyCh:
			p.pollAndEnqueue()
		case <-ticker.C:
			p.pollAndEnqueue()
		}
	}
}

func (p *Pool) pollAndEnqueue() {
	if p.pollCtx.Err() != nil {
		return
	}

	freeSlots := cap(p.taskQueue) - len(p.taskQueue)
	if freeSlots <= 0 {
		return
	}

	tasks, err := p.taskRepo.ClaimPending(p.pollCtx, freeSlots)
	if err != nil {
		if p.pollCtx.Err() == nil {
			p.logger.Error("failed to claim pending tasks", zap.Error(err))
		}
		return
	}

	for i := range tasks {
		t := tasks[i]
		if !p.enqueueFromPoller(t.ID, t.MeetingID) {
			// Очередь закрыта или поллер остановлен — возвращаем задачу и встречу обратно в created.
			resetCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			p.resetTaskAndMeeting(resetCtx, t.ID, t.MeetingID)
			cancel()
		}
	}
}

func (p *Pool) enqueueFromPoller(taskID, meetingID string) bool {
	p.queueMu.RLock()
	defer p.queueMu.RUnlock()

	if p.closed || p.pollCtx.Err() != nil {
		return false
	}

	select {
	case p.taskQueue <- TaskItem{TaskID: taskID, MeetingID: meetingID}:
		p.logger.Info("task enqueued from database",
			zap.String("task_id", taskID),
			zap.String("meeting_id", meetingID),
		)
		return true
	default:
		return false
	}
}

// worker — отдельный воркер, обрабатывающий задачи до закрытия и опустошения очереди.
func (p *Pool) worker(id int) {
	defer p.workersWg.Done()

	p.logger.Info("worker started", zap.Int("worker_id", id))

	for task := range p.taskQueue {
		if p.workCtx.Err() != nil {
			resetCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			p.resetTaskAndMeeting(resetCtx, task.TaskID, task.MeetingID)
			cancel()
			continue
		}

		p.logger.Info("processing task",
			zap.Int("worker_id", id),
			zap.String("task_id", task.TaskID),
		)

		if err := p.processingService.ProcessMeeting(p.workCtx, task.TaskID); err != nil {
			p.logger.Error("task processing failed",
				zap.Int("worker_id", id),
				zap.String("task_id", task.TaskID),
				zap.Error(err),
			)
		} else {
			p.logger.Info("task processing completed",
				zap.Int("worker_id", id),
				zap.String("task_id", task.TaskID),
			)
		}

		// Сразу пробуждаем поллер, если в БД ждут другие задачи.
		p.Notify()
	}

	p.logger.Info("worker shutting down", zap.Int("worker_id", id))
}

func (p *Pool) resetTaskAndMeeting(ctx context.Context, taskID, meetingID string) {
	if p.meetingTx != nil && meetingID != "" {
		if err := p.meetingTx.UpdateStatuses(ctx, taskID, meetingID, domain.TaskStatusCreated, ""); err != nil {
			p.logger.Error("failed to reset task and meeting status",
				zap.String("task_id", taskID),
				zap.String("meeting_id", meetingID),
				zap.Error(err),
			)
		}
		return
	}

	if err := p.taskRepo.UpdateStatus(ctx, taskID, domain.TaskStatusCreated, ""); err != nil {
		p.logger.Error("failed to reset task status",
			zap.String("task_id", taskID),
			zap.Error(err),
		)
	}
}

// Shutdown корректно завершает работу пула со стандартным тайм-аутом.
func (p *Pool) Shutdown() {
	p.ShutdownWithTimeout(defaultShutdownTimeout)
}

// ShutdownWithTimeout прекращает приём новых задач, ждёт завершения текущих до timeout, затем принудительно отменяет workCtx.
func (p *Pool) ShutdownWithTimeout(timeout time.Duration) {
	p.logger.Info("shutting down worker pool", zap.Duration("timeout", timeout))

	// 1. Останавливаем поллер, чтобы новые задачи из БД больше не выбирались.
	p.pollCancel()
	p.pollerWg.Wait()

	// 2. Синхронно с Submit закрываем очередь.
	p.queueMu.Lock()
	if !p.closed {
		p.closed = true
		close(p.taskQueue)
	}
	p.queueMu.Unlock()

	// 3. Ждём завершения уже выполняющихся и принятых в очередь задач в пределах тайм-аута.
	done := make(chan struct{})
	go func() {
		p.workersWg.Wait()
		close(done)
	}()

	if timeout <= 0 {
		p.workCancel()
		<-done
		p.logger.Info("worker pool shutdown complete after immediate cancel")
		return
	}

	timer := time.NewTimer(timeout)
	defer timer.Stop()

	select {
	case <-done:
		p.workCancel()
		p.logger.Info("worker pool shutdown complete")
	case <-timer.C:
		p.logger.Warn("worker pool shutdown timeout exceeded, cancelling active tasks",
			zap.Duration("timeout", timeout),
		)
		p.workCancel()
		<-done
		p.logger.Info("worker pool shutdown complete after cancel")
	}
}

// RecoverPendingTasks восстанавливает незавершённые задачи из всех нетерминальных состояний
// и синхронно сбрасывает статус соответствующих встреч в created.
func (p *Pool) RecoverPendingTasks(ctx context.Context) error {
	p.logger.Info("recovering pending tasks")

	inFlightStatuses := []domain.TaskStatus{
		domain.TaskStatusProcessing,
		domain.TaskStatusTranscribed,
		domain.TaskStatusSummarized,
	}

	recovered := 0
	for _, status := range inFlightStatuses {
		tasks, err := p.taskRepo.GetByStatus(ctx, status)
		if err != nil {
			return fmt.Errorf("failed to get tasks with status %s: %w", status, err)
		}

		for _, task := range tasks {
			var resetErr error
			if p.meetingTx != nil && task.MeetingID != "" {
				resetErr = p.meetingTx.UpdateStatuses(ctx, task.ID, task.MeetingID, domain.TaskStatusCreated, "")
			} else {
				resetErr = p.taskRepo.UpdateStatus(ctx, task.ID, domain.TaskStatusCreated, "")
			}
			if resetErr != nil {
				p.logger.Error("failed to reset task and meeting status",
					zap.String("task_id", task.ID),
					zap.String("meeting_id", task.MeetingID),
					zap.String("from_status", string(status)),
					zap.Error(resetErr),
				)
				continue
			}

			recovered++
			p.logger.Info("task and meeting reset to created for recovery",
				zap.String("task_id", task.ID),
				zap.String("meeting_id", task.MeetingID),
				zap.String("from_status", string(status)),
			)
		}
	}

	createdTasks, err := p.taskRepo.GetByStatus(ctx, domain.TaskStatusCreated)
	if err != nil {
		return fmt.Errorf("failed to get created tasks: %w", err)
	}

	if recovered == 0 && len(createdTasks) == 0 {
		p.logger.Info("no pending tasks to recover")
		return nil
	}

	p.logger.Info("pending tasks ready for recovery",
		zap.Int("reset_count", recovered),
		zap.Int("total_created", len(createdTasks)),
	)

	p.Notify()
	return nil
}
