package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/jmoiron/sqlx"

	"github.com/MartsinovichDanya/pgc_brief/internal/domain"
)

// MeetingRepo — реализация MeetingRepository для PostgreSQL.
type MeetingRepo struct {
	db *sqlx.DB
}

// NewMeetingRepo создаёт новый репозиторий встреч.
func NewMeetingRepo(db *sqlx.DB) *MeetingRepo {
	return &MeetingRepo{db: db}
}

// Create создаёт новую встречу.
func (r *MeetingRepo) Create(ctx context.Context, meeting *domain.Meeting) error {
	query := `
		INSERT INTO meetings (id, user_id, title, file_name, status, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
	`
	_, err := r.db.ExecContext(ctx, query,
		meeting.ID, meeting.UserID, meeting.Title, meeting.FileName,
		meeting.Status, meeting.CreatedAt, meeting.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("failed to create meeting: %w", err)
	}
	return nil
}

// GetByID находит встречу по ID.
func (r *MeetingRepo) GetByID(ctx context.Context, id string) (*domain.Meeting, error) {
	query := `
		SELECT id, user_id, title, file_name, status, created_at, updated_at
		FROM meetings
		WHERE id = $1
	`
	var meeting domain.Meeting
	err := r.db.GetContext(ctx, &meeting, query, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, fmt.Errorf("failed to get meeting by id: %w", err)
	}
	return &meeting, nil
}

// GetByIDAndUserID находит встречу по ID с проверкой владельца.
func (r *MeetingRepo) GetByIDAndUserID(ctx context.Context, id, userID string) (*domain.Meeting, error) {
	query := `
		SELECT id, user_id, title, file_name, status, created_at, updated_at
		FROM meetings
		WHERE id = $1 AND user_id = $2
	`
	var meeting domain.Meeting
	err := r.db.GetContext(ctx, &meeting, query, id, userID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, fmt.Errorf("failed to get meeting by id and user_id: %w", err)
	}
	return &meeting, nil
}

// ListByUserID возвращает список встреч пользователя с пагинацией.
func (r *MeetingRepo) ListByUserID(ctx context.Context, userID string, limit, offset int) ([]domain.Meeting, int, error) {
	countQuery := `SELECT COUNT(*) FROM meetings WHERE user_id = $1`
	var total int
	if err := r.db.GetContext(ctx, &total, countQuery, userID); err != nil {
		return nil, 0, fmt.Errorf("failed to count meetings: %w", err)
	}

	listQuery := `
		SELECT id, user_id, title, file_name, status, created_at, updated_at
		FROM meetings
		WHERE user_id = $1
		ORDER BY created_at DESC
		LIMIT $2 OFFSET $3
	`
	var meetings []domain.Meeting
	if err := r.db.SelectContext(ctx, &meetings, listQuery, userID, limit, offset); err != nil {
		return nil, 0, fmt.Errorf("failed to list meetings: %w", err)
	}

	return meetings, total, nil
}

// UpdateTitle обновляет название встречи с проверкой владельца.
func (r *MeetingRepo) UpdateTitle(ctx context.Context, id, userID, title string) error {
	query := `
		UPDATE meetings
		SET title = $1, updated_at = NOW()
		WHERE id = $2 AND user_id = $3
	`
	result, err := r.db.ExecContext(ctx, query, title, id, userID)
	if err != nil {
		return fmt.Errorf("failed to update meeting title: %w", err)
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

// Search выполняет поиск встреч по названию, файлу, транскрипции и выжимке.
func (r *MeetingRepo) Search(ctx context.Context, userID, query string) ([]domain.Meeting, error) {
	searchQuery := `
		SELECT DISTINCT m.id, m.user_id, m.title, m.file_name, m.status, m.created_at, m.updated_at
		FROM meetings m
		LEFT JOIN transcriptions t ON t.meeting_id = m.id
		LEFT JOIN summaries s ON s.meeting_id = m.id
		WHERE m.user_id = $1
		  AND (
			  m.title ILIKE '%' || $2 || '%'
			  OR to_tsvector('russian', COALESCE(m.title, '') || ' ' || COALESCE(m.file_name, '')) @@ plainto_tsquery('russian', $2)
			  OR t.text_tsv @@ plainto_tsquery('russian', $2)
			  OR s.text_tsv @@ plainto_tsquery('russian', $2)
		  )
		ORDER BY m.created_at DESC
	`

	var meetings []domain.Meeting
	if err := r.db.SelectContext(ctx, &meetings, searchQuery, userID, query); err != nil {
		return nil, fmt.Errorf("failed to search meetings: %w", err)
	}

	return meetings, nil
}

// UpdateStatus обновляет статус встречи.
func (r *MeetingRepo) UpdateStatus(ctx context.Context, id, status string) error {
	query := `
		UPDATE meetings
		SET status = $1, updated_at = NOW()
		WHERE id = $2
	`
	result, err := r.db.ExecContext(ctx, query, status, id)
	if err != nil {
		return fmt.Errorf("failed to update meeting status: %w", err)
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

// Delete удаляет встречу по ID.
func (r *MeetingRepo) Delete(ctx context.Context, id string) error {
	query := `DELETE FROM meetings WHERE id = $1`
	result, err := r.db.ExecContext(ctx, query, id)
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

// DeleteByUserID удаляет встречу с проверкой владельца.
func (r *MeetingRepo) DeleteByUserID(ctx context.Context, id, userID string) error {
	query := `DELETE FROM meetings WHERE id = $1 AND user_id = $2`
	result, err := r.db.ExecContext(ctx, query, id, userID)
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
