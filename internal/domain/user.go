package domain

import "time"

// User представляет пользователя системы.
type User struct {
	ID         string    `db:"id"`
	ExternalID string    `db:"external_id"`
	Source     string    `db:"source"`
	CreatedAt  time.Time `db:"created_at"`
}

// Возможные источники регистрации пользователя.
const (
	UserSourceCLI      = "cli"
	UserSourceTelegram = "telegram"
)
