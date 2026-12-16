package repository

import (
	"context"

	"github.com/MartsinovichDanya/pgc_brief/internal/domain"
)

// UserRepository описывает операции с пользователями.
type UserRepository interface {
	Create(ctx context.Context, user *domain.User) error
	GetOrCreate(ctx context.Context, user *domain.User) (*domain.User, error)
	GetByExternalID(ctx context.Context, externalID, source string) (*domain.User, error)
	GetByID(ctx context.Context, id string) (*domain.User, error)
}

// MeetingRepository описывает операции с встречами.
type MeetingRepository interface {
	Create(ctx context.Context, meeting *domain.Meeting) error
	GetByID(ctx context.Context, id string) (*domain.Meeting, error)
	GetByIDAndUserID(ctx context.Context, id, userID string) (*domain.Meeting, error)
	ListByUserID(ctx context.Context, userID string, limit, offset int) ([]domain.Meeting, int, error)
	UpdateStatus(ctx context.Context, id, status string) error
	UpdateTitle(ctx context.Context, id, userID, title string) error
	Delete(ctx context.Context, id string) error
	DeleteByUserID(ctx context.Context, id, userID string) error
	Search(ctx context.Context, userID, query string) ([]domain.Meeting, error)
}

// TaskRepository описывает операции с задачами обработки.
type TaskRepository interface {
	Create(ctx context.Context, task *domain.ProcessingTask) error
	GetByMeetingID(ctx context.Context, meetingID string) (*domain.ProcessingTask, error)
	GetByID(ctx context.Context, id string) (*domain.ProcessingTask, error)
	UpdateStatus(ctx context.Context, id string, status domain.TaskStatus, errMsg string) error
	GetByStatus(ctx context.Context, status domain.TaskStatus) ([]domain.ProcessingTask, error)
	ClaimPending(ctx context.Context, limit int) ([]domain.ProcessingTask, error)
}

// MeetingTaskTxRepository описывает транзакционные операции со встречами и задачами.
type MeetingTaskTxRepository interface {
	CreateMeetingWithTask(ctx context.Context, meeting *domain.Meeting, task *domain.ProcessingTask) error
	DeleteMeetingCascade(ctx context.Context, meetingID, userID string) error
	UpdateStatuses(ctx context.Context, taskID, meetingID string, status domain.TaskStatus, errMsg string) error
	RetryMeetingTx(ctx context.Context, userID, meetingID string, newTask *domain.ProcessingTask) error
}

// TranscriptionRepository описывает операции с транскрипциями.
type TranscriptionRepository interface {
	Save(ctx context.Context, t domain.Transcription) error
	GetByMeetingID(ctx context.Context, meetingID string) (*domain.Transcription, error)
}

// SummaryRepository описывает операции с краткими выжимками.
type SummaryRepository interface {
	Save(ctx context.Context, s domain.Summary) error
	GetByMeetingID(ctx context.Context, meetingID string) (*domain.Summary, error)
	GetAllByUserID(ctx context.Context, userID string, limit int) ([]domain.Summary, error)
}

// ChatMessageRepository описывает операции с сообщениями чата.
type ChatMessageRepository interface {
	Save(ctx context.Context, msg *domain.ChatMessage) error
	GetByMeetingID(ctx context.Context, meetingID string) ([]domain.ChatMessage, error)
	GetByUserID(ctx context.Context, userID string, limit, offset int) ([]domain.ChatMessage, error)
}
