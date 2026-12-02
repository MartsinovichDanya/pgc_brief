package domain

import "time"

// TaskStatus описывает статус задачи обработки встречи.
type TaskStatus string

// Возможные статусы задачи обработки.
const (
	TaskStatusCreated     TaskStatus = "created"
	TaskStatusProcessing  TaskStatus = "processing"
	TaskStatusTranscribed TaskStatus = "transcribed"
	TaskStatusSummarized  TaskStatus = "summarized"
	TaskStatusCompleted   TaskStatus = "completed"
	TaskStatusFailed      TaskStatus = "failed"
)

// IsValid проверяет, является ли статус допустимым.
func (s TaskStatus) IsValid() bool {
	switch s {
	case TaskStatusCreated,
		TaskStatusProcessing,
		TaskStatusTranscribed,
		TaskStatusSummarized,
		TaskStatusCompleted,
		TaskStatusFailed:
		return true
	}
	return false
}

// String возвращает строковое представление статуса.
func (s TaskStatus) String() string {
	return string(s)
}

// ProcessingTask представляет задачу обработки встречи.
type ProcessingTask struct {
	ID        string     `db:"id"`
	MeetingID string     `db:"meeting_id"`
	Status    TaskStatus `db:"status"`
	Error     string     `db:"error"`
	CreatedAt time.Time  `db:"created_at"`
	UpdatedAt time.Time  `db:"updated_at"`
}
