package postgres

import (
	"context"
	"fmt"

	"github.com/jmoiron/sqlx"

	"github.com/MartsinovichDanya/pgc_brief/internal/domain"
)

// ChatMessageRepo — реализация ChatMessageRepository для PostgreSQL.
type ChatMessageRepo struct {
	db *sqlx.DB
}

// NewChatMessageRepo создаёт новый репозиторий сообщений чата.
func NewChatMessageRepo(db *sqlx.DB) *ChatMessageRepo {
	return &ChatMessageRepo{db: db}
}

// Save сохраняет сообщение чата.
func (r *ChatMessageRepo) Save(ctx context.Context, msg *domain.ChatMessage) error {
	query := `
		INSERT INTO chat_messages (id, meeting_id, user_id, question, answer, created_at)
		VALUES ($1, $2, $3, $4, $5, $6)
	`
	_, err := r.db.ExecContext(ctx, query,
		msg.ID, msg.MeetingID, msg.UserID,
		msg.Question, msg.Answer, msg.CreatedAt,
	)
	if err != nil {
		return fmt.Errorf("failed to save chat message: %w", err)
	}
	return nil
}

// GetByMeetingID возвращает все сообщения чата для конкретной встречи.
func (r *ChatMessageRepo) GetByMeetingID(ctx context.Context, meetingID string) ([]domain.ChatMessage, error) {
	query := `
		SELECT id, meeting_id, user_id, question, answer, created_at
		FROM chat_messages
		WHERE meeting_id = $1
		ORDER BY created_at ASC
	`
	var messages []domain.ChatMessage
	if err := r.db.SelectContext(ctx, &messages, query, meetingID); err != nil {
		return nil, fmt.Errorf("failed to get chat messages by meeting_id: %w", err)
	}
	return messages, nil
}

// GetByUserID возвращает сообщения чата пользователя с пагинацией.
func (r *ChatMessageRepo) GetByUserID(ctx context.Context, userID string, limit, offset int) ([]domain.ChatMessage, error) {
	query := `
		SELECT id, meeting_id, user_id, question, answer, created_at
		FROM chat_messages
		WHERE user_id = $1
		ORDER BY created_at DESC
		LIMIT $2 OFFSET $3
	`
	var messages []domain.ChatMessage
	if err := r.db.SelectContext(ctx, &messages, query, userID, limit, offset); err != nil {
		return nil, fmt.Errorf("failed to get chat messages by user_id: %w", err)
	}
	return messages, nil
}
