package postgres

import (
	"context"
	"fmt"

	"github.com/jmoiron/sqlx"

	"github.com/MartsinovichDanya/pgc_brief/internal/domain"
)

// MeetingTaskTx выполняет атомарное создание встречи и задачи обработки.
type MeetingTaskTx struct {
	db *sqlx.DB
}

// NewMeetingTaskTx создаёт новый транзакционный репозиторий.
func NewMeetingTaskTx(db *sqlx.DB) *MeetingTaskTx {
	return &MeetingTaskTx{db: db}
}

// CreateMeetingWithTask атомарно создаёт встречу и задачу обработки в одной транзакции.
func (tx *MeetingTaskTx) CreateMeetingWithTask(ctx context.Context, meeting *domain.Meeting, task *domain.ProcessingTask) error {
	sqlxTx, err := tx.db.BeginTxx(ctx, nil)
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer func() {
		if err != nil {
			_ = sqlxTx.Rollback()
		}
	}()

	// Создаём встречу
	meetingQuery := `
		INSERT INTO meetings (id, user_id, title, file_name, status, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
	`
	_, err = sqlxTx.ExecContext(ctx, meetingQuery,
		meeting.ID, meeting.UserID, meeting.Title, meeting.FileName,
		meeting.Status, meeting.CreatedAt, meeting.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("failed to insert meeting in transaction: %w", err)
	}

	// Создаём задачу обработки
	taskQuery := `
		INSERT INTO processing_tasks (id, meeting_id, status, error, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6)
	`
	_, err = sqlxTx.ExecContext(ctx, taskQuery,
		task.ID, task.MeetingID, task.Status, task.Error,
		task.CreatedAt, task.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("failed to insert task in transaction: %w", err)
	}

	// Коммитим транзакцию
	if err = sqlxTx.Commit(); err != nil {
		return fmt.Errorf("failed to commit transaction: %w", err)
	}

	return nil
}

// DeleteMeetingCascade атомарно удаляет встречу и все связанные данные.
func (tx *MeetingTaskTx) DeleteMeetingCascade(ctx context.Context, meetingID, userID string) error {
	sqlxTx, err := tx.db.BeginTxx(ctx, nil)
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer func() {
		if err != nil {
			_ = sqlxTx.Rollback()
		}
	}()

	// Проверяем, что встреча принадлежит пользователю
	checkQuery := `SELECT id FROM meetings WHERE id = $1 AND user_id = $2`
	var meetingExists string
	err = sqlxTx.GetContext(ctx, &meetingExists, checkQuery, meetingID, userID)
	if err != nil {
		return fmt.Errorf("meeting not found or access denied: %w", err)
	}

	// Удаляем связанные данные (каскадно через foreign key, но явно для надёжности)
	deleteQueries := []string{
		`DELETE FROM chat_messages WHERE meeting_id = $1`,
		`DELETE FROM summaries WHERE meeting_id = $1`,
		`DELETE FROM transcriptions WHERE meeting_id = $1`,
		`DELETE FROM processing_tasks WHERE meeting_id = $1`,
		`DELETE FROM meetings WHERE id = $1`,
	}

	for _, query := range deleteQueries {
		_, err = sqlxTx.ExecContext(ctx, query, meetingID)
		if err != nil {
			return fmt.Errorf("failed to delete related data: %w", err)
		}
	}

	if err = sqlxTx.Commit(); err != nil {
		return fmt.Errorf("failed to commit transaction: %w", err)
	}

	return nil
}
