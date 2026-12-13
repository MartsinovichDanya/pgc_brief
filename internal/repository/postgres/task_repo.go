package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/jmoiron/sqlx"

	"github.com/MartsinovichDanya/pgc_brief/internal/domain"
)

// TaskRepo — реализация TaskRepository для PostgreSQL.
type TaskRepo struct {
	db *sqlx.DB
}

// NewTaskRepo создаёт новый репозиторий задач.
func NewTaskRepo(db *sqlx.DB) *TaskRepo {
	return &TaskRepo{db: db}
}

// Create создаёт новую задачу обработки.
func (r *TaskRepo) Create(ctx context.Context, task *domain.ProcessingTask) error {
	query := `
		INSERT INTO processing_tasks (id, meeting_id, status, error, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6)
	`
	_, err := r.db.ExecContext(ctx, query,
		task.ID, task.MeetingID, task.Status, task.Error,
		task.CreatedAt, task.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("failed to create task: %w", err)
	}
	return nil
}

// GetByMeetingID находит задачу по ID встречи.
func (r *TaskRepo) GetByMeetingID(ctx context.Context, meetingID string) (*domain.ProcessingTask, error) {
	query := `
		SELECT id, meeting_id, status, error, created_at, updated_at
		FROM processing_tasks
		WHERE meeting_id = $1
		ORDER BY created_at DESC
		LIMIT 1
	`
	var task domain.ProcessingTask
	err := r.db.GetContext(ctx, &task, query, meetingID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, fmt.Errorf("failed to get task by meeting_id: %w", err)
	}
	return &task, nil
}

// GetByID находит задачу по ID.
func (r *TaskRepo) GetByID(ctx context.Context, id string) (*domain.ProcessingTask, error) {
	query := `
		SELECT id, meeting_id, status, error, created_at, updated_at
		FROM processing_tasks
		WHERE id = $1
	`
	var task domain.ProcessingTask
	err := r.db.GetContext(ctx, &task, query, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, fmt.Errorf("failed to get task by id: %w", err)
	}
	return &task, nil
}

// UpdateStatus обновляет статус задачи и текст ошибки.
func (r *TaskRepo) UpdateStatus(ctx context.Context, id string, status domain.TaskStatus, errMsg string) error {
	query := `
		UPDATE processing_tasks
		SET status = $1, error = $2, updated_at = NOW()
		WHERE id = $3
	`
	result, err := r.db.ExecContext(ctx, query, status, errMsg, id)
	if err != nil {
		return fmt.Errorf("failed to update task status: %w", err)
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

// GetByStatus возвращает все задачи с указанным статусом.
func (r *TaskRepo) GetByStatus(ctx context.Context, status domain.TaskStatus) ([]domain.ProcessingTask, error) {
	query := `
		SELECT id, meeting_id, status, error, created_at, updated_at
		FROM processing_tasks
		WHERE status = $1
		ORDER BY created_at ASC
	`
	var tasks []domain.ProcessingTask
	if err := r.db.SelectContext(ctx, &tasks, query, status); err != nil {
		return nil, fmt.Errorf("failed to get tasks by status: %w", err)
	}
	return tasks, nil
}

// ClaimPending атомарно забирает до limit задач в статусе created и переводит их в processing.
func (r *TaskRepo) ClaimPending(ctx context.Context, limit int) ([]domain.ProcessingTask, error) {
	if limit <= 0 {
		return nil, nil
	}

	query := `
		UPDATE processing_tasks
		SET status = $1, error = '', updated_at = NOW()
		WHERE id IN (
			SELECT id
			FROM processing_tasks
			WHERE status = $2
			ORDER BY created_at ASC
			LIMIT $3
			FOR UPDATE SKIP LOCKED
		)
		RETURNING id, meeting_id, status, error, created_at, updated_at
	`

	var tasks []domain.ProcessingTask
	if err := r.db.SelectContext(ctx, &tasks, query, domain.TaskStatusProcessing, domain.TaskStatusCreated, limit); err != nil {
		return nil, fmt.Errorf("failed to claim pending tasks: %w", err)
	}
	return tasks, nil
}
