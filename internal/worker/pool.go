package worker

import (
	"context"
	"fmt"
	"sync"

	"go.uber.org/zap"

	"github.com/MartsinovichDanya/pgc_brief/internal/repository"
)

// TaskItem представляет задачу для обработки.
type TaskItem struct {
	TaskID string
}

// ProcessingServiceInterface описывает интерфейс для обработки задач.
type ProcessingServiceInterface interface {
	ProcessMeeting(ctx context.Context, taskID string) error
}

// Pool управляет пулом воркеров для асинхронной обработки задач.
type Pool struct {
	taskQueue         chan TaskItem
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
	ctx, cancel := context.WithCancel(context.Background())

	return &Pool{
		taskQueue:         make(chan TaskItem, queueSize),
		workers:           workers,
		processingService: processingService,
		taskRepo:          taskRepo,
		logger:            logger,
		ctx:               ctx,
		cancel:            cancel,
	}
}

// Start запускает пул воркеров.
func (p *Pool) Start() {
	p.logger.Info("starting worker pool", zap.Int("workers", p.workers))

	for i := 0; i < p.workers; i++ {
		p.wg.Add(1)
		go p.worker(i)
	}
}

// worker — отдельный воркер, обрабатывающий задачи из очереди.
func (p *Pool) worker(id int) {
	defer p.wg.Done()

	p.logger.Info("worker started", zap.Int("worker_id", id))

	for {
		select {
		case <-p.ctx.Done():
			p.logger.Info("worker shutting down", zap.Int("worker_id", id))
			return
		case task, ok := <-p.taskQueue:
			if !ok {
				p.logger.Info("task queue closed, worker exiting", zap.Int("worker_id", id))
				return
			}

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
		}
	}
}

// Submit добавляет задачу в очередь.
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

// Shutdown корректно завершает работу пула.
func (p *Pool) Shutdown() {
	p.logger.Info("shutting down worker pool")

	// Отменяем контекст, чтобы воркеры завершили работу
	p.cancel()

	// Закрываем канал задач
	close(p.taskQueue)

	// Ждём завершения всех воркеров
	p.wg.Wait()

	p.logger.Info("worker pool shutdown complete")
}

// RecoverPendingTasks восстанавливает незавершённые задачи при старте.
func (p *Pool) RecoverPendingTasks(ctx context.Context) error {
	p.logger.Info("recovering pending tasks")

	// Находим задачи в статусе processing
	tasks, err := p.taskRepo.GetByStatus(ctx, "processing")
	if err != nil {
		return fmt.Errorf("failed to get pending tasks: %w", err)
	}

	if len(tasks) == 0 {
		p.logger.Info("no pending tasks to recover")
		return nil
	}

	p.logger.Info("found pending tasks to recover", zap.Int("count", len(tasks)))

	// Переводим их в статус created и ставим в очередь
	for _, task := range tasks {
		if err := p.taskRepo.UpdateStatus(ctx, task.ID, "created", ""); err != nil {
			p.logger.Error("failed to reset task status",
				zap.String("task_id", task.ID),
				zap.Error(err),
			)
			continue
		}

		if err := p.Submit(TaskItem{TaskID: task.ID}); err != nil {
			p.logger.Error("failed to submit recovered task",
				zap.String("task_id", task.ID),
				zap.Error(err),
			)
			continue
		}

		p.logger.Info("task recovered and submitted", zap.String("task_id", task.ID))
	}

	return nil
}
