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

const defaultPollInterval = 2 * time.Second

// TaskItem представляет задачу для обработки.
type TaskItem struct {
	TaskID string
}

// ProcessingServiceInterface описывает интерфейс для обработки задач.
type ProcessingServiceInterface interface {
	ProcessMeeting(ctx context.Context, taskID string) error
}

// Pool управляет пулом воркеров для асинхронной обработки задач из PostgreSQL.
type Pool struct {
	taskQueue         chan TaskItem
	notifyCh          chan struct{}
	pollInterval      time.Duration
	workers           int
	processingService ProcessingServiceInterface
	taskRepo          repository.TaskRepository
	logger            *zap.Logger
	wg                sync.WaitGroup
	ctx               context.Context
	cancel            context.CancelFunc
}

// NewPool создаёт новый пул воркеров.
func NewPool(
	workers int,
	queueSize int,
	processingService ProcessingServiceInterface,
	taskRepo repository.TaskRepository,
	logger *zap.Logger,
) *Pool {
	if workers <= 0 {
		workers = 1
	}
	if queueSize <= 0 {
		queueSize = workers
	}

	ctx, cancel := context.WithCancel(context.Background())

	return &Pool{
		taskQueue:         make(chan TaskItem, queueSize),
		notifyCh:          make(chan struct{}, 1),
		pollInterval:      defaultPollInterval,
		workers:           workers,
		processingService: processingService,
		taskRepo:          taskRepo,
		logger:            logger,
		ctx:               ctx,
		cancel:            cancel,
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
		p.wg.Add(1)
		go p.worker(i)
	}

	p.wg.Add(1)
	go p.poller()
}

// Notify сигнализирует поллеру о появлении новых задач в БД (неблокирующий вызов).
func (p *Pool) Notify() {
	select {
	case p.notifyCh <- struct{}{}:
	default:
	}
}

// Submit оставлен для совместимости и добавляет задачу в локальную очередь, если есть место.
func (p *Pool) Submit(task TaskItem) error {
	select {
	case p.taskQueue <- task:
		p.logger.Info("task submitted to queue", zap.String("task_id", task.TaskID))
		return nil
	case <-p.ctx.Done():
		return fmt.Errorf("pool is shutting down, cannot submit task: %w", p.ctx.Err())
	default:
		return fmt.Errorf("task queue is full")
	}
}

func (p *Pool) poller() {
	defer p.wg.Done()

	ticker := time.NewTicker(p.pollInterval)
	defer ticker.Stop()

	p.pollAndEnqueue()

	for {
		select {
		case <-p.ctx.Done():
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
	if p.ctx.Err() != nil {
		return
	}

	freeSlots := cap(p.taskQueue) - len(p.taskQueue)
	if freeSlots <= 0 {
		return
	}

	tasks, err := p.taskRepo.ClaimPending(p.ctx, freeSlots)
	if err != nil {
		if p.ctx.Err() == nil {
			p.logger.Error("failed to claim pending tasks", zap.Error(err))
		}
		return
	}

	for i := range tasks {
		taskID := tasks[i].ID
		select {
		case p.taskQueue <- TaskItem{TaskID: taskID}:
			p.logger.Info("task enqueued from database", zap.String("task_id", taskID))
		case <-p.ctx.Done():
			// Возвращаем незапущенную задачу обратно в created, чтобы не ждать рестарта.
			resetCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			_ = p.taskRepo.UpdateStatus(resetCtx, taskID, domain.TaskStatusCreated, "")
			cancel()
			return
		}
	}
}

// worker — отдельный воркер, обрабатывающий задачи из очереди.
func (p *Pool) worker(id int) {
	defer p.wg.Done()

	p.logger.Info("worker started", zap.Int("worker_id", id))

	for {
		if p.ctx.Err() != nil {
			p.logger.Info("worker shutting down", zap.Int("worker_id", id))
			return
		}

		select {
		case <-p.ctx.Done():
			p.logger.Info("worker shutting down", zap.Int("worker_id", id))
			return
		case task := <-p.taskQueue:
			p.logger.Info("processing task",
				zap.Int("worker_id", id),
				zap.String("task_id", task.TaskID),
			)

			if err := p.processingService.ProcessMeeting(p.ctx, task.TaskID); err != nil {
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
	}
}

// Shutdown корректно завершает работу пула.
func (p *Pool) Shutdown() {
	p.logger.Info("shutting down worker pool")
	p.cancel()
	p.wg.Wait()
	p.logger.Info("worker pool shutdown complete")
}

// RecoverPendingTasks восстанавливает зависшие задачи после аварийного завершения.
func (p *Pool) RecoverPendingTasks(ctx context.Context) error {
	p.logger.Info("recovering pending tasks")

	tasks, err := p.taskRepo.GetByStatus(ctx, domain.TaskStatusProcessing)
	if err != nil {
		return fmt.Errorf("failed to get pending tasks: %w", err)
	}

	if len(tasks) == 0 {
		p.logger.Info("no pending tasks to recover")
		return nil
	}

	p.logger.Info("found pending tasks to recover", zap.Int("count", len(tasks)))

	for _, task := range tasks {
		if err := p.taskRepo.UpdateStatus(ctx, task.ID, domain.TaskStatusCreated, ""); err != nil {
			p.logger.Error("failed to reset task status",
				zap.String("task_id", task.ID),
				zap.Error(err),
			)
			continue
		}
		p.logger.Info("task reset to created for recovery", zap.String("task_id", task.ID))
	}

	p.Notify()
	return nil
}
