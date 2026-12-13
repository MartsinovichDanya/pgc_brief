package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/MartsinovichDanya/pgc_brief/internal/domain"
	"github.com/MartsinovichDanya/pgc_brief/internal/llm"
	"github.com/MartsinovichDanya/pgc_brief/internal/repository"
	"github.com/MartsinovichDanya/pgc_brief/internal/speech"
)

const statusUpdateTimeout = 5 * time.Second

// ProcessingService предоставляет бизнес-логику для обработки встреч.
type ProcessingService struct {
	taskRepo          repository.TaskRepository
	meetingRepo       repository.MeetingRepository
	transcriptionRepo repository.TranscriptionRepository
	summaryRepo       repository.SummaryRepository
	meetingTx         repository.MeetingTaskTxRepository
	speechClient      speech.Client
	llmClient         llm.Client
	logger            *zap.Logger
}

// NewProcessingService создаёт новый сервис обработки.
func NewProcessingService(
	taskRepo repository.TaskRepository,
	meetingRepo repository.MeetingRepository,
	transcriptionRepo repository.TranscriptionRepository,
	summaryRepo repository.SummaryRepository,
	meetingTx repository.MeetingTaskTxRepository,
	speechClient speech.Client,
	llmClient llm.Client,
) *ProcessingService {
	return &ProcessingService{
		taskRepo:          taskRepo,
		meetingRepo:       meetingRepo,
		transcriptionRepo: transcriptionRepo,
		summaryRepo:       summaryRepo,
		meetingTx:         meetingTx,
		speechClient:      speechClient,
		llmClient:         llmClient,
		logger:            zap.NewNop(),
	}
}

// WithLogger подключает логгер к сервису обработки.
func (s *ProcessingService) WithLogger(logger *zap.Logger) *ProcessingService {
	if logger != nil {
		s.logger = logger
	}
	return s
}

// ProcessMeeting выполняет полный пайплайн обработки встречи.
func (s *ProcessingService) ProcessMeeting(ctx context.Context, taskID string) error {
	task, err := s.taskRepo.GetByID(ctx, taskID)
	if err != nil {
		return fmt.Errorf("failed to get task: %w", err)
	}

	meeting, err := s.meetingRepo.GetByID(ctx, task.MeetingID)
	if err != nil {
		return fmt.Errorf("failed to get meeting: %w", err)
	}

	if updateErr := s.meetingTx.UpdateStatuses(ctx, taskID, meeting.ID, domain.TaskStatusProcessing, ""); updateErr != nil {
		if isShutdownCancel(ctx, updateErr) {
			s.handleShutdownCancel(taskID, meeting.ID)
		}
		return fmt.Errorf("failed to update statuses to processing: %w", updateErr)
	}

	// Шаг 1: Распознавание речи
	transcription, err := s.speechClient.Transcribe(ctx, meeting.FileName)
	if err != nil {
		if isShutdownCancel(ctx, err) {
			s.handleShutdownCancel(taskID, meeting.ID)
			return fmt.Errorf("speech transcription interrupted by shutdown: %w", err)
		}
		s.handleProcessingError(taskID, meeting.ID, domain.ErrSpeechClient, err)
		return fmt.Errorf("speech transcription failed: %w", err)
	}

	// Сохраняем транскрипцию
	transcriptionEntity := domain.Transcription{
		ID:        uuid.New().String(),
		MeetingID: meeting.ID,
		Text:      transcription,
		CreatedAt: time.Now(),
	}
	if saveErr := s.transcriptionRepo.Save(ctx, transcriptionEntity); saveErr != nil {
		if isShutdownCancel(ctx, saveErr) {
			s.handleShutdownCancel(taskID, meeting.ID)
			return fmt.Errorf("saving transcription interrupted by shutdown: %w", saveErr)
		}
		s.handleProcessingError(taskID, meeting.ID, domain.ErrDatabase, saveErr)
		return fmt.Errorf("failed to save transcription: %w", saveErr)
	}

	if updateErr := s.meetingTx.UpdateStatuses(ctx, taskID, meeting.ID, domain.TaskStatusTranscribed, ""); updateErr != nil {
		if isShutdownCancel(ctx, updateErr) {
			s.handleShutdownCancel(taskID, meeting.ID)
			return fmt.Errorf("updating status to transcribed interrupted by shutdown: %w", updateErr)
		}
		s.handleProcessingError(taskID, meeting.ID, domain.ErrDatabase, updateErr)
		return fmt.Errorf("failed to update statuses to transcribed: %w", updateErr)
	}

	// Шаг 2: Получение краткой выжимки
	summary, err := s.llmClient.Summarize(ctx, transcription)
	if err != nil {
		if isShutdownCancel(ctx, err) {
			s.handleShutdownCancel(taskID, meeting.ID)
			return fmt.Errorf("summarization interrupted by shutdown: %w", err)
		}
		s.handleProcessingError(taskID, meeting.ID, domain.ErrLLMClient, err)
		return fmt.Errorf("summarization failed: %w", err)
	}

	// Сохраняем выжимку
	summaryEntity := domain.Summary{
		ID:        uuid.New().String(),
		MeetingID: meeting.ID,
		Text:      summary,
		CreatedAt: time.Now(),
	}
	if saveErr := s.summaryRepo.Save(ctx, summaryEntity); saveErr != nil {
		if isShutdownCancel(ctx, saveErr) {
			s.handleShutdownCancel(taskID, meeting.ID)
			return fmt.Errorf("saving summary interrupted by shutdown: %w", saveErr)
		}
		s.handleProcessingError(taskID, meeting.ID, domain.ErrDatabase, saveErr)
		return fmt.Errorf("failed to save summary: %w", saveErr)
	}

	if updateErr := s.meetingTx.UpdateStatuses(ctx, taskID, meeting.ID, domain.TaskStatusSummarized, ""); updateErr != nil {
		if isShutdownCancel(ctx, updateErr) {
			s.handleShutdownCancel(taskID, meeting.ID)
			return fmt.Errorf("updating status to summarized interrupted by shutdown: %w", updateErr)
		}
		s.handleProcessingError(taskID, meeting.ID, domain.ErrDatabase, updateErr)
		return fmt.Errorf("failed to update statuses to summarized: %w", updateErr)
	}

	// Финальный статус: completed
	if updateErr := s.meetingTx.UpdateStatuses(ctx, taskID, meeting.ID, domain.TaskStatusCompleted, ""); updateErr != nil {
		if isShutdownCancel(ctx, updateErr) {
			s.handleShutdownCancel(taskID, meeting.ID)
			return fmt.Errorf("completing task interrupted by shutdown: %w", updateErr)
		}
		s.handleProcessingError(taskID, meeting.ID, domain.ErrDatabase, updateErr)
		return fmt.Errorf("failed to update statuses to completed: %w", updateErr)
	}

	return nil
}

func isShutdownCancel(ctx context.Context, err error) bool {
	return ctx.Err() != nil && errors.Is(err, context.Canceled)
}

// handleShutdownCancel при штатной остановке приложения возвращает задачу в created, а не в failed.
func (s *ProcessingService) handleShutdownCancel(taskID, meetingID string) {
	updateCtx, cancel := context.WithTimeout(context.Background(), statusUpdateTimeout)
	defer cancel()

	if err := s.meetingTx.UpdateStatuses(updateCtx, taskID, meetingID, domain.TaskStatusCreated, ""); err != nil {
		s.logger.Error("failed to reset task status on shutdown",
			zap.String("task_id", taskID),
			zap.String("meeting_id", meetingID),
			zap.Error(err),
		)
	}
}

// handleProcessingError сохраняет статус failed в отдельном контексте, устойчивом к отмене рабочего контекста.
func (s *ProcessingService) handleProcessingError(taskID, meetingID string, domainErr, originalErr error) {
	errMsg := fmt.Sprintf("%s: %v", domainErr, originalErr)

	updateCtx, cancel := context.WithTimeout(context.Background(), statusUpdateTimeout)
	defer cancel()

	if err := s.meetingTx.UpdateStatuses(updateCtx, taskID, meetingID, domain.TaskStatusFailed, errMsg); err != nil {
		s.logger.Error("failed to update task and meeting status to failed",
			zap.String("task_id", taskID),
			zap.String("meeting_id", meetingID),
			zap.Error(err),
		)
	}
}

// GetTaskStatus возвращает статус задачи по ID встречи.
func (s *ProcessingService) GetTaskStatus(ctx context.Context, userID, meetingID string) (*domain.ProcessingTask, error) {
	_, err := s.meetingRepo.GetByIDAndUserID(ctx, meetingID, userID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return nil, domain.ErrAccessDenied
		}
		return nil, fmt.Errorf("failed to get meeting: %w", err)
	}

	task, err := s.taskRepo.GetByMeetingID(ctx, meetingID)
	if err != nil {
		return nil, fmt.Errorf("failed to get task: %w", err)
	}

	return task, nil
}

// RetryMeeting атомарно перезапускает обработку встречи, если её последняя задача завершилась с ошибкой.
func (s *ProcessingService) RetryMeeting(ctx context.Context, userID, meetingID string) (*domain.ProcessingTask, error) {
	now := time.Now()
	newTask := &domain.ProcessingTask{
		ID:        uuid.New().String(),
		MeetingID: meetingID,
		Status:    domain.TaskStatusCreated,
		Error:     "",
		CreatedAt: now,
		UpdatedAt: now,
	}

	if err := s.meetingTx.RetryMeetingTx(ctx, userID, meetingID, newTask); err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return nil, domain.ErrAccessDenied
		}
		return nil, fmt.Errorf("failed to retry meeting: %w", err)
	}

	return newTask, nil
}
