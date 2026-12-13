package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/MartsinovichDanya/pgc_brief/internal/domain"
	"github.com/MartsinovichDanya/pgc_brief/internal/repository"
)

// MeetingService предоставляет бизнес-логику для работы с встречами.
type MeetingService struct {
	meetingRepo repository.MeetingRepository
	taskRepo    repository.TaskRepository
	meetingTx   repository.MeetingTaskTxRepository
	logger      *zap.Logger
}

// NewMeetingService создаёт новый сервис встреч.
func NewMeetingService(
	meetingRepo repository.MeetingRepository,
	taskRepo repository.TaskRepository,
	meetingTx repository.MeetingTaskTxRepository,
) *MeetingService {
	return &MeetingService{
		meetingRepo: meetingRepo,
		taskRepo:    taskRepo,
		meetingTx:   meetingTx,
		logger:      zap.NewNop(),
	}
}

// WithLogger подключает логгер к сервису встреч.
func (s *MeetingService) WithLogger(logger *zap.Logger) *MeetingService {
	if logger != nil {
		s.logger = logger
	}
	return s
}

// LoadMeeting создаёт новую встречу и задачу обработки.
func (s *MeetingService) LoadMeeting(ctx context.Context, userID, fileName string) (*domain.Meeting, *domain.ProcessingTask, error) {
	return s.LoadMeetingWithTitle(ctx, userID, fileName, "")
}

// LoadMeetingWithTitle создаёт новую встречу с названием и задачу обработки.
func (s *MeetingService) LoadMeetingWithTitle(ctx context.Context, userID, fileName, title string) (*domain.Meeting, *domain.ProcessingTask, error) {
	now := time.Now()

	meeting := &domain.Meeting{
		ID:        uuid.New().String(),
		UserID:    userID,
		Title:     strings.TrimSpace(title),
		FileName:  fileName,
		Status:    string(domain.TaskStatusCreated),
		CreatedAt: now,
		UpdatedAt: now,
	}

	task := &domain.ProcessingTask{
		ID:        uuid.New().String(),
		MeetingID: meeting.ID,
		Status:    domain.TaskStatusCreated,
		Error:     "",
		CreatedAt: now,
		UpdatedAt: now,
	}

	if err := s.meetingTx.CreateMeetingWithTask(ctx, meeting, task); err != nil {
		return nil, nil, fmt.Errorf("failed to create meeting with task: %w", err)
	}

	return meeting, task, nil
}

// RenameMeeting обновляет название встречи.
func (s *MeetingService) RenameMeeting(ctx context.Context, userID, meetingID, title string) (*domain.Meeting, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return nil, fmt.Errorf("title cannot be empty")
	}

	// Проверяем существование и доступ
	if _, err := s.GetMeeting(ctx, userID, meetingID); err != nil {
		return nil, err
	}

	if err := s.meetingRepo.UpdateTitle(ctx, meetingID, userID, title); err != nil {
		return nil, fmt.Errorf("failed to rename meeting: %w", err)
	}

	return s.GetMeeting(ctx, userID, meetingID)
}

// GetMeeting возвращает встречу по ID с проверкой прав доступа.
func (s *MeetingService) GetMeeting(ctx context.Context, userID, meetingID string) (*domain.Meeting, error) {
	meeting, err := s.meetingRepo.GetByIDAndUserID(ctx, meetingID, userID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return nil, domain.ErrAccessDenied
		}
		return nil, fmt.Errorf("failed to get meeting: %w", err)
	}
	return meeting, nil
}

// ListMeetings возвращает список встреч пользователя с пагинацией.
func (s *MeetingService) ListMeetings(ctx context.Context, userID string, limit, offset int) ([]domain.Meeting, int, error) {
	if limit <= 0 {
		limit = 20
	}
	if offset < 0 {
		offset = 0
	}

	meetings, total, err := s.meetingRepo.ListByUserID(ctx, userID, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to list meetings: %w", err)
	}

	return meetings, total, nil
}

// DeleteMeeting удаляет встречу из БД (с проверкой прав) и очищает исходный файл из хранилища.
func (s *MeetingService) DeleteMeeting(ctx context.Context, userID, meetingID string) error {
	meeting, err := s.GetMeeting(ctx, userID, meetingID)
	if err != nil {
		return err
	}

	if err := s.meetingTx.DeleteMeetingCascade(ctx, meetingID, userID); err != nil {
		return fmt.Errorf("failed to delete meeting: %w", err)
	}

	filePath := strings.TrimSpace(meeting.FileName)
	if filePath != "" {
		if rmErr := os.Remove(filePath); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
			s.logger.Warn("failed to remove meeting file from storage",
				zap.String("meeting_id", meetingID),
				zap.String("file_path", filePath),
				zap.Error(rmErr),
			)
		}
	}

	return nil
}

// SearchMeetings выполняет поиск встреч по ключевому слову.
func (s *MeetingService) SearchMeetings(ctx context.Context, userID, query string) ([]domain.Meeting, error) {
	if query == "" {
		return nil, fmt.Errorf("search query is empty")
	}

	meetings, err := s.meetingRepo.Search(ctx, userID, query)
	if err != nil {
		return nil, fmt.Errorf("failed to search meetings: %w", err)
	}

	return meetings, nil
}
