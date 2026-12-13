package handler

import (
	"context"
	"errors"
	"fmt"

	"github.com/MartsinovichDanya/pgc_brief/internal/domain"
	"github.com/MartsinovichDanya/pgc_brief/internal/repository"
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
	transcriptionRepo repository.TranscriptionRepository
	summaryRepo       repository.SummaryRepository
}

// NewDispatcher создаёт новый обработчик команд.
func NewDispatcher(
	userService *service.UserService,
	meetingService *service.MeetingService,
	processingService *service.ProcessingService,
	chatService *service.ChatService,
	workerPool *worker.Pool,
	transcriptionRepo repository.TranscriptionRepository,
	summaryRepo repository.SummaryRepository,
) *Dispatcher {
	return &Dispatcher{
		userService:       userService,
		meetingService:    meetingService,
		processingService: processingService,
		chatService:       chatService,
		workerPool:        workerPool,
		transcriptionRepo: transcriptionRepo,
		summaryRepo:       summaryRepo,
	}
}

// HandleRegisterCLI регистрирует нового CLI-пользователя с паролем.
func (d *Dispatcher) HandleRegisterCLI(ctx context.Context, username, password string) (*domain.User, error) {
	user, err := d.userService.RegisterCLIUser(ctx, username, password)
	if err != nil {
		return nil, fmt.Errorf("failed to register user: %w", err)
	}
	return user, nil
}

// HandleLoginCLI аутентифицирует CLI-пользователя по логину и паролю.
func (d *Dispatcher) HandleLoginCLI(ctx context.Context, username, password string) (*domain.User, error) {
	user, err := d.userService.AuthenticateCLIUser(ctx, username, password)
	if err != nil {
		return nil, fmt.Errorf("failed to login user: %w", err)
	}
	return user, nil
}

// HandleStartTelegram регистрирует или возвращает пользователя Telegram (вызывается только после проверки секрета бота).
func (d *Dispatcher) HandleStartTelegram(ctx context.Context, externalID string) (*domain.User, error) {
	user, err := d.userService.GetOrCreateUser(ctx, externalID, domain.UserSourceTelegram)
	if err != nil {
		return nil, fmt.Errorf("failed to start telegram user: %w", err)
	}
	return user, nil
}

// HandleLoad загружает файл и создаёт задачу на обработку.
func (d *Dispatcher) HandleLoad(ctx context.Context, userID, fileName string) (*domain.Meeting, *domain.ProcessingTask, error) {
	return d.HandleLoadWithTitle(ctx, userID, fileName, "")
}

// HandleLoadWithTitle загружает файл с указанным названием и создаёт задачу на обработку.
func (d *Dispatcher) HandleLoadWithTitle(ctx context.Context, userID, fileName, title string) (*domain.Meeting, *domain.ProcessingTask, error) {
	meeting, task, err := d.meetingService.LoadMeetingWithTitle(ctx, userID, fileName, title)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to load meeting: %w", err)
	}

	// Задача надёжно сохранена в PostgreSQL; уведомляем поллер для немедленной обработки.
	d.workerPool.Notify()

	return meeting, task, nil
}

// HandleRename переименовывает встречу.
func (d *Dispatcher) HandleRename(ctx context.Context, userID, meetingID, title string) (*domain.Meeting, error) {
	meeting, err := d.meetingService.RenameMeeting(ctx, userID, meetingID, title)
	if err != nil {
		return nil, fmt.Errorf("failed to rename meeting: %w", err)
	}
	return meeting, nil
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

// HandleGet возвращает встречу.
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

// MeetingFullResponse — полный ответ о встрече с транскрипцией и выжимкой.
type MeetingFullResponse struct {
	Meeting       *domain.Meeting       `json:"meeting"`
	Transcription *domain.Transcription `json:"transcription,omitempty"`
	Summary       *domain.Summary       `json:"summary,omitempty"`
}

// GetTranscription возвращает транскрипцию по ID встречи.
func (d *Dispatcher) GetTranscription(ctx context.Context, meetingID string) (*domain.Transcription, error) {
	transcription, err := d.transcriptionRepo.GetByMeetingID(ctx, meetingID)
	if err != nil {
		return nil, fmt.Errorf("failed to get transcription: %w", err)
	}
	return transcription, nil
}

// GetSummary возвращает выжимку по ID встречи.
func (d *Dispatcher) GetSummary(ctx context.Context, meetingID string) (*domain.Summary, error) {
	summary, err := d.summaryRepo.GetByMeetingID(ctx, meetingID)
	if err != nil {
		return nil, fmt.Errorf("failed to get summary: %w", err)
	}
	return summary, nil
}

// HandleGetFull возвращает полную информацию о встрече: встречу + транскрипцию + выжимку.
func (d *Dispatcher) HandleGetFull(ctx context.Context, userID, meetingID string) (*MeetingFullResponse, error) {
	meeting, err := d.meetingService.GetMeeting(ctx, userID, meetingID)
	if err != nil {
		return nil, fmt.Errorf("failed to get meeting: %w", err)
	}

	resp := &MeetingFullResponse{
		Meeting: meeting,
	}

	transcription, tErr := d.transcriptionRepo.GetByMeetingID(ctx, meetingID)
	if tErr != nil && !errors.Is(tErr, domain.ErrNotFound) {
		return nil, fmt.Errorf("failed to get transcription: %w", tErr)
	}
	if tErr == nil {
		resp.Transcription = transcription
	}

	summary, sErr := d.summaryRepo.GetByMeetingID(ctx, meetingID)
	if sErr != nil && !errors.Is(sErr, domain.ErrNotFound) {
		return nil, fmt.Errorf("failed to get summary: %w", sErr)
	}
	if sErr == nil {
		resp.Summary = summary
	}

	return resp, nil
}

// HandleRetry перезапускает обработку встречи.
func (d *Dispatcher) HandleRetry(ctx context.Context, userID, meetingID string) (*domain.ProcessingTask, error) {
	task, err := d.processingService.RetryMeeting(ctx, userID, meetingID)
	if err != nil {
		return nil, fmt.Errorf("failed to retry: %w", err)
	}

	// Новая задача уже в PostgreSQL в статусе created; уведомляем поллер.
	d.workerPool.Notify()

	return task, nil
}

// HandleDelete удаляет встречу.
func (d *Dispatcher) HandleDelete(ctx context.Context, userID, meetingID string) error {
	if err := d.meetingService.DeleteMeeting(ctx, userID, meetingID); err != nil {
		return fmt.Errorf("failed to delete meeting: %w", err)
	}
	return nil
}
