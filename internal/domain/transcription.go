package domain

import "time"

// Transcription представляет текстовую расшифровку аудиозаписи встречи.
type Transcription struct {
	ID        string    `db:"id"`
	MeetingID string    `db:"meeting_id"`
	Text      string    `db:"text"`
	CreatedAt time.Time `db:"created_at"`
}
