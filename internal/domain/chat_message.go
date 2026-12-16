package domain

import "time"

// ChatMessage представляет вопрос пользователя и ответ LLM.
type ChatMessage struct {
	ID        string    `db:"id"`
	MeetingID *string   `db:"meeting_id"` // nil — если вопрос ко всем встречам
	UserID    string    `db:"user_id"`
	Question  string    `db:"question"`
	Answer    string    `db:"answer"`
	CreatedAt time.Time `db:"created_at"`
}
