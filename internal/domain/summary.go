package domain

import "time"

// Summary представляет краткую выжимку по материалам встречи.
type Summary struct {
	ID        string    `db:"id"`
	MeetingID string    `db:"meeting_id"`
	Text      string    `db:"text"`
	CreatedAt time.Time `db:"created_at"`
}
