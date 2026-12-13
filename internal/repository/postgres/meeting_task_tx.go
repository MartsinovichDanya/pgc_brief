package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/jmoiron/sqlx"

	"github.com/MartsinovichDanya/pgc_brief/internal/domain"
)

// MeetingTaskTx выполняет транзакционные операции со встречами и задачами.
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

	if err = sqlxTx.Commit(); err != nil {
		return fmt.Errorf("failed to commit transaction: %w", err)
	}

	return nil
}

// DeleteMeetingCascade удаляет встречу с проверкой владельца; связанные таблицы очищаются внешними ключами БД.
func (tx *MeetingTaskTx) DeleteMeetingCascade(ctx context.Context, meetingID, userID string) error {
	query := `DELETE FROM meetings WHERE id = $1 AND user_id = $2`
	result, err := tx.db.ExecContext(ctx, query, meetingID, userID)
	if err != nil {
		return fmt.Errorf("failed to delete meeting: %w", err)
	}

	rows, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to get rows affected: %w", err)
	}
	if rows == 0 {
		return domain.ErrNotFound
	}

	return nil
}

// UpdateStatuses атомарно обновляет статус задачи и статус встречи в одной транзакции.
func (tx *MeetingTaskTx) UpdateStatuses(ctx context.Context, taskID, meetingID string, status domain.TaskStatus, errMsg string) error {
	sqlxTx, err := tx.db.BeginTxx(ctx, nil)
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer func() {
		if err != nil {
			_ = sqlxTx.Rollback()
		}
	}()

	taskQuery := `
		UPDATE processing_tasks
		SET status = $1, error = $2, updated_at = NOW()
		WHERE id = $3
	`
	res, err := sqlxTx.ExecContext(ctx, taskQuery, status, errMsg, taskID)
	if err != nil {
		return fmt.Errorf("failed to update task status: %w", err)
	}
	rows, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to get task rows affected: %w", err)
	}
	if rows == 0 {
		err = domain.ErrNotFound
		return err
	}

	meetingQuery := `
		UPDATE meetings
		SET status = $1, updated_at = NOW()
		WHERE id = $2
	`
	res, err = sqlxTx.ExecContext(ctx, meetingQuery, string(status), meetingID)
	if err != nil {
		return fmt.Errorf("failed to update meeting status: %w", err)
	}
	rows, err = res.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to get meeting rows affected: %w", err)
	}
	if rows == 0 {
		err = domain.ErrNotFound
		return err
	}

	if err = sqlxTx.Commit(); err != nil {
		return fmt.Errorf("failed to commit status update transaction: %w", err)
	}

	return nil
}

// RetryMeetingTx атомарно проверяет права, статус последней задачи и создаёт новую задачу перезапуска.
func (tx *MeetingTaskTx) RetryMeetingTx(ctx context.Context, userID, meetingID string, newTask *domain.ProcessingTask) error {
	if newTask == nil {
		return fmt.Errorf("newTask must not be nil")
	}

	sqlxTx, err := tx.db.BeginTxx(ctx, nil)
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer func() {
		if err != nil {
			_ = sqlxTx.Rollback()
		}
	}()

	// Блокируем строку встречи FOR UPDATE, чтобы конкурентные retry выполнялись последовательно.
	var lockedID string
	checkQuery := `SELECT id FROM meetings WHERE id = $1 AND user_id = $2 FOR UPDATE`
	err = sqlxTx.GetContext(ctx, &lockedID, checkQuery, meetingID, userID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			err = domain.ErrNotFound
			return err
		}
		return fmt.Errorf("failed to lock meeting: %w", err)
	}

	var lastStatus domain.TaskStatus
	lastTaskQuery := `
		SELECT status
		FROM processing_tasks
		WHERE meeting_id = $1
		ORDER BY created_at DESC
		LIMIT 1
	`
	err = sqlxTx.GetContext(ctx, &lastStatus, lastTaskQuery, meetingID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			err = domain.ErrNotFound
			return err
		}
		return fmt.Errorf("failed to get latest task: %w", err)
	}

	if lastStatus != domain.TaskStatusFailed {
		err = fmt.Errorf("cannot retry task with status %s: %w", lastStatus, domain.ErrInvalidStatus)
		return err
	}

	insertTaskQuery := `
		INSERT INTO processing_tasks (id, meeting_id, status, error, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6)
	`
	_, err = sqlxTx.ExecContext(ctx, insertTaskQuery,
		newTask.ID, newTask.MeetingID, newTask.Status, newTask.Error,
		newTask.CreatedAt, newTask.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("failed to insert retry task: %w", err)
	}

	updateMeetingQuery := `
		UPDATE meetings
		SET status = $1, updated_at = NOW()
		WHERE id = $2
	`
	_, err = sqlxTx.ExecContext(ctx, updateMeetingQuery, string(domain.TaskStatusCreated), meetingID)
	if err != nil {
		return fmt.Errorf("failed to update meeting status: %w", err)
	}

	if err = sqlxTx.Commit(); err != nil {
		return fmt.Errorf("failed to commit retry transaction: %w", err)
	}

	return nil
}
