package handler

import (
	"context"
	"fmt"

	"github.com/MartsinovichDanya/pgc_brief/internal/domain"
	"github.com/MartsinovichDanya/pgc_brief/internal/service"
	"github.com/MartsinovichDanya/pgc_brief/internal/worker"
)

// Dispatcher обрабатывает команды от различных интерфейсов (CLI, Telegram).
type Dispatcher struct {
	userService       *service.UserService
	meetingService    *service.MeetingService
	processingService *service.ProcessingService
	chatService       *service.ChatService
	workerPool        *worker.Pool
}

// NewDispatcher создаёт новый обработчик команд.
func NewDispatcher(
	userService *service.UserService,
	meetingService *service.MeetingService,
	processingService *service.ProcessingService,
	chatService *service.ChatService,
	workerPool *worker.Pool,
) *Dispatcher {
	return &Dispatcher{
		userService:       userService,
		meetingService:    meetingService,
		processingService: processingService,
		chatService:       chatService,
		workerPool:        workerPool,
	}
}

// HandleStart регистрирует пользователя или возвращает существующего.
func (d *Dispatcher) HandleStart(ctx context.Context, externalID, source string) (*domain.User, error) {
	user, err := d.userService.GetOrCreateUser(ctx, externalID, source)
	if err != nil {
		return nil, fmt.Errorf("failed to start: %w", err)
	}
	return user, nil
}

// HandleLoad загружает файл и создаёт задачу на обработку.
func (d *Dispatcher) HandleLoad(ctx context.Context, userID, fileName string) (*domain.Meeting, *domain.ProcessingTask, error) {
	// Создаём встречу и задачу
	meeting, task, err := d.meetingService.LoadMeeting(ctx, userID, fileName)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to load meeting: %w", err)
	}

	// Отправляем задачу в worker pool
	if err := d.workerPool.Submit(worker.TaskItem{TaskID: task.ID}); err != nil {
		return nil, nil, fmt.Errorf("failed to submit task: %w", err)
	}

	return meeting, task, nil
}

// HandleList возвращает список встреч пользователя.
func (d *Dispatcher) HandleList(ctx context.Context, userID string, limit, offset int) ([]domain.Meeting, int, error) {
	meetings, total, err := d.meetingService.ListMeetings(ctx, userID, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to list meetings: %w", err)
	}
	return meetings, total, nil
}

// HandleStatus возвращает статус задачи обработки.
func (d *Dispatcher) HandleStatus(ctx context.Context, userID, meetingID string) (*domain.ProcessingTask, error) {
	task, err := d.processingService.GetTaskStatus(ctx, userID, meetingID)
	if err != nil {
		return nil, fmt.Errorf("failed to get status: %w", err)
	}
	return task, nil
}

// HandleGet возвращает транскрипцию встречи.
func (d *Dispatcher) HandleGet(ctx context.Context, userID, meetingID string) (*domain.Meeting, error) {
	meeting, err := d.meetingService.GetMeeting(ctx, userID, meetingID)
	if err != nil {
		return nil, fmt.Errorf("failed to get meeting: %w", err)
	}
	return meeting, nil
}

// HandleFind выполняет поиск встреч по ключевому слову.
func (d *Dispatcher) HandleFind(ctx context.Context, userID, query string) ([]domain.Meeting, error) {
	meetings, err := d.meetingService.SearchMeetings(ctx, userID, query)
	if err != nil {
		return nil, fmt.Errorf("failed to search meetings: %w", err)
	}
	return meetings, nil
}

// HandleChat задаёт вопрос LLM.
func (d *Dispatcher) HandleChat(ctx context.Context, userID string, meetingID *string, question string) (string, error) {
	answer, err := d.chatService.AskQuestion(ctx, userID, meetingID, question)
	if err != nil {
		return "", fmt.Errorf("failed to chat: %w", err)
	}
	return answer, nil
}

// HandleRetry перезапускает обработку встречи.
func (d *Dispatcher) HandleRetry(ctx context.Context, userID, meetingID string) (*domain.ProcessingTask, error) {
	task, err := d.processingService.RetryMeeting(ctx, userID, meetingID)
	if err != nil {
		return nil, fmt.Errorf("failed to retry: %w", err)
	}

	// Отправляем задачу в worker pool
	if err := d.workerPool.Submit(worker.TaskItem{TaskID: task.ID}); err != nil {
		return nil, fmt.Errorf("failed to submit task: %w", err)
	}

	return task, nil
}

// HandleDelete удаляет встречу.
func (d *Dispatcher) HandleDelete(ctx context.Context, userID, meetingID string) error {
	if err := d.meetingService.DeleteMeeting(ctx, userID, meetingID); err != nil {
		return fmt.Errorf("failed to delete meeting: %w", err)
	}
	return nil
}
