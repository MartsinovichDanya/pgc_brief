package service

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/MartsinovichDanya/pgc_brief/internal/domain"
	"github.com/MartsinovichDanya/pgc_brief/internal/llm"
	"github.com/MartsinovichDanya/pgc_brief/internal/repository"
	"github.com/MartsinovichDanya/pgc_brief/internal/speech"
)

// ProcessingService предоставляет бизнес-логику для обработки встреч.
type ProcessingService struct {
	taskRepo          repository.TaskRepository
	meetingRepo       repository.MeetingRepository
	transcriptionRepo repository.TranscriptionRepository
	summaryRepo       repository.SummaryRepository
	speechClient      speech.Client
	llmClient         llm.Client
}

// NewProcessingService создаёт новый сервис обработки.
func NewProcessingService(
	taskRepo repository.TaskRepository,
	meetingRepo repository.MeetingRepository,
	transcriptionRepo repository.TranscriptionRepository,
	summaryRepo repository.SummaryRepository,
	speechClient speech.Client,
	llmClient llm.Client,
) *ProcessingService {
	return &ProcessingService{
		taskRepo:          taskRepo,
		meetingRepo:       meetingRepo,
		transcriptionRepo: transcriptionRepo,
		summaryRepo:       summaryRepo,
		speechClient:      speechClient,
		llmClient:         llmClient,
	}
}

// ProcessMeeting выполняет полный пайплайн обработки встречи.
func (s *ProcessingService) ProcessMeeting(ctx context.Context, taskID string) error {
	// Получаем задачу
	task, err := s.taskRepo.GetByID(ctx, taskID)
	if err != nil {
		return fmt.Errorf("failed to get task: %w", err)
	}

	// Получаем встречу
	meeting, err := s.meetingRepo.GetByID(ctx, task.MeetingID)
	if err != nil {
		return fmt.Errorf("failed to get meeting: %w", err)
	}

	// Обновляем статус на processing
	if updateErr := s.taskRepo.UpdateStatus(ctx, taskID, domain.TaskStatusProcessing, ""); updateErr != nil {
		return fmt.Errorf("failed to update task status to processing: %w", updateErr)
	}
	if updateErr := s.meetingRepo.UpdateStatus(ctx, meeting.ID, string(domain.TaskStatusProcessing)); updateErr != nil {
		return fmt.Errorf("failed to update meeting status to processing: %w", updateErr)
	}

	// Шаг 1: Распознавание речи
	transcription, err := s.speechClient.Transcribe(ctx, meeting.FileName)
	if err != nil {
		s.handleProcessingError(ctx, taskID, meeting.ID, domain.ErrSpeechClient, err)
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
		s.handleProcessingError(ctx, taskID, meeting.ID, domain.ErrDatabase, saveErr)
		return fmt.Errorf("failed to save transcription: %w", saveErr)
	}

	// Обновляем статус на transcribed
	if updateErr := s.taskRepo.UpdateStatus(ctx, taskID, domain.TaskStatusTranscribed, ""); updateErr != nil {
		return fmt.Errorf("failed to update task status to transcribed: %w", updateErr)
	}
	if updateErr := s.meetingRepo.UpdateStatus(ctx, meeting.ID, string(domain.TaskStatusTranscribed)); updateErr != nil {
		return fmt.Errorf("failed to update meeting status to transcribed: %w", updateErr)
	}

	// Шаг 2: Получение краткой выжимки
	summary, err := s.llmClient.Summarize(ctx, transcription)
	if err != nil {
		s.handleProcessingError(ctx, taskID, meeting.ID, domain.ErrLLMClient, err)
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
		s.handleProcessingError(ctx, taskID, meeting.ID, domain.ErrDatabase, saveErr)
		return fmt.Errorf("failed to save summary: %w", saveErr)
	}

	// Обновляем статус на summarized
	if updateErr := s.taskRepo.UpdateStatus(ctx, taskID, domain.TaskStatusSummarized, ""); updateErr != nil {
		return fmt.Errorf("failed to update task status to summarized: %w", updateErr)
	}
	if updateErr := s.meetingRepo.UpdateStatus(ctx, meeting.ID, string(domain.TaskStatusSummarized)); updateErr != nil {
		return fmt.Errorf("failed to update meeting status to summarized: %w", updateErr)
	}

	// Финальный статус: completed
	if updateErr := s.taskRepo.UpdateStatus(ctx, taskID, domain.TaskStatusCompleted, ""); updateErr != nil {
		return fmt.Errorf("failed to update task status to completed: %w", updateErr)
	}
	if updateErr := s.meetingRepo.UpdateStatus(ctx, meeting.ID, string(domain.TaskStatusCompleted)); updateErr != nil {
		return fmt.Errorf("failed to update meeting status to completed: %w", updateErr)
	}

	return nil
}

// handleProcessingError обрабатывает ошибку обработки и обновляет статус на failed.
func (s *ProcessingService) handleProcessingError(ctx context.Context, taskID, meetingID string, domainErr, originalErr error) {
	errMsg := fmt.Sprintf("%s: %v", domainErr, originalErr)

	// Обновляем статус задачи на failed
	if err := s.taskRepo.UpdateStatus(ctx, taskID, domain.TaskStatusFailed, errMsg); err != nil {
		// Логируем ошибку обновления статуса (но не прерываем выполнение)
		fmt.Printf("failed to update task status to failed: %v\n", err)
	}

	// Обновляем статус встречи на failed
	if err := s.meetingRepo.UpdateStatus(ctx, meetingID, string(domain.TaskStatusFailed)); err != nil {
		fmt.Printf("failed to update meeting status to failed: %v\n", err)
	}
}

// GetTaskStatus возвращает статус задачи по ID встречи.
func (s *ProcessingService) GetTaskStatus(ctx context.Context, userID, meetingID string) (*domain.ProcessingTask, error) {
	// Проверяем, что встреча принадлежит пользователю
	_, err := s.meetingRepo.GetByIDAndUserID(ctx, meetingID, userID)
	if err != nil {
		return nil, domain.ErrAccessDenied
	}

	// Получаем задачу
	task, err := s.taskRepo.GetByMeetingID(ctx, meetingID)
	if err != nil {
		return nil, fmt.Errorf("failed to get task: %w", err)
	}

	return task, nil
}

// RetryMeeting перезапускает обработку встречи, если она завершилась с ошибкой.
func (s *ProcessingService) RetryMeeting(ctx context.Context, userID, meetingID string) (*domain.ProcessingTask, error) {
	// Проверяем, что встреча принадлежит пользователю
	_, err := s.meetingRepo.GetByIDAndUserID(ctx, meetingID, userID)
	if err != nil {
		return nil, domain.ErrAccessDenied
	}

	// Получаем текущую задачу
	task, err := s.taskRepo.GetByMeetingID(ctx, meetingID)
	if err != nil {
		return nil, fmt.Errorf("failed to get task: %w", err)
	}

	// Проверяем, что задача в статусе failed
	if task.Status != domain.TaskStatusFailed {
		return nil, fmt.Errorf("cannot retry task with status %s: %w", task.Status, domain.ErrInvalidStatus)
	}

	// Создаём новую задачу
	newTask := &domain.ProcessingTask{
		ID:        uuid.New().String(),
		MeetingID: meetingID,
		Status:    domain.TaskStatusCreated,
		Error:     "",
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}

	// Сохраняем новую задачу
	if err := s.taskRepo.Create(ctx, newTask); err != nil {
		return nil, fmt.Errorf("failed to create new task: %w", err)
	}

	// Обновляем статус встречи на created
	if err := s.meetingRepo.UpdateStatus(ctx, meetingID, string(domain.TaskStatusCreated)); err != nil {
		return nil, fmt.Errorf("failed to update meeting status: %w", err)
	}

	return newTask, nil
}
