package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/jmoiron/sqlx"

	"github.com/MartsinovichDanya/pgc_brief/internal/domain"
)

const defaultSummariesLimit = 50

// SummaryRepo — реализация SummaryRepository для PostgreSQL.
type SummaryRepo struct {
	db *sqlx.DB
}

// NewSummaryRepo создаёт новый репозиторий выжимок.
func NewSummaryRepo(db *sqlx.DB) *SummaryRepo {
	return &SummaryRepo{db: db}
}

// Save сохраняет краткую выжимку. Если для встречи уже есть выжимка — обновляет её.
func (r *SummaryRepo) Save(ctx context.Context, s domain.Summary) error {
	query := `
		INSERT INTO summaries (id, meeting_id, text, created_at)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (meeting_id) DO UPDATE
		SET text = EXCLUDED.text, created_at = EXCLUDED.created_at
	`
	_, err := r.db.ExecContext(ctx, query, s.ID, s.MeetingID, s.Text, s.CreatedAt)
	if err != nil {
		return fmt.Errorf("failed to save summary: %w", err)
	}
	return nil
}

// GetByMeetingID находит выжимку по ID встречи.
func (r *SummaryRepo) GetByMeetingID(ctx context.Context, meetingID string) (*domain.Summary, error) {
	query := `
		SELECT id, meeting_id, text, created_at
		FROM summaries
		WHERE meeting_id = $1
	`
	var s domain.Summary
	err := r.db.GetContext(ctx, &s, query, meetingID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, fmt.Errorf("failed to get summary by meeting_id: %w", err)
	}
	return &s, nil
}

// GetAllByUserID возвращает до limit последних выжимок встреч пользователя (от новых к старым).
func (r *SummaryRepo) GetAllByUserID(ctx context.Context, userID string, limit int) ([]domain.Summary, error) {
	if limit <= 0 {
		limit = defaultSummariesLimit
	}

	query := `
		SELECT s.id, s.meeting_id, s.text, s.created_at
		FROM summaries s
		JOIN meetings m ON m.id = s.meeting_id
		WHERE m.user_id = $1
		ORDER BY s.created_at DESC
		LIMIT $2
	`
	var summaries []domain.Summary
	if err := r.db.SelectContext(ctx, &summaries, query, userID, limit); err != nil {
		return nil, fmt.Errorf("failed to get summaries by user_id: %w", err)
	}
	return summaries, nil
}
