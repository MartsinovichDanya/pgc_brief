package domain

import "time"

// User представляет пользователя системы.
type User struct {
	ID           string    `db:"id" json:"id"`
	ExternalID   string    `db:"external_id" json:"external_id"`
	Source       string    `db:"source" json:"source"`
	PasswordHash string    `db:"password_hash" json:"-"`
	CreatedAt    time.Time `db:"created_at" json:"created_at"`
}

// Возможные источники регистрации пользователя.
const (
	UserSourceCLI      = "cli"
	UserSourceTelegram = "telegram"
)
