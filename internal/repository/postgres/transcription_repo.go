package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jmoiron/sqlx"

	"github.com/MartsinovichDanya/pgc_brief/internal/domain"
)

// TranscriptionRepo — реализация TranscriptionRepository для PostgreSQL.
type TranscriptionRepo struct {
	db *sqlx.DB
}

// NewTranscriptionRepo создаёт новый репозиторий транскрипций.
func NewTranscriptionRepo(db *sqlx.DB) *TranscriptionRepo {
	return &TranscriptionRepo{db: db}
}

// Save сохраняет транскрипцию. Если для встречи уже есть транскрипция — обновляет её.
func (r *TranscriptionRepo) Save(ctx context.Context, t domain.Transcription) error {
	query := `
		INSERT INTO transcriptions (id, meeting_id, text, created_at)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (meeting_id) DO UPDATE
		SET text = EXCLUDED.text, created_at = EXCLUDED.created_at
	`
	_, err := r.db.ExecContext(ctx, query, t.ID, t.MeetingID, t.Text, t.CreatedAt)
	if err != nil {
		return fmt.Errorf("failed to save transcription: %w", err)
	}
	return nil
}

// GetByMeetingID находит транскрипцию по ID встречи.
func (r *TranscriptionRepo) GetByMeetingID(ctx context.Context, meetingID string) (*domain.Transcription, error) {
	query := `
		SELECT id, meeting_id, text, created_at
		FROM transcriptions
		WHERE meeting_id = $1
	`
	var t domain.Transcription
	err := r.db.GetContext(ctx, &t, query, meetingID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, fmt.Errorf("failed to get transcription by meeting_id: %w", err)
	}
	return &t, nil
}
