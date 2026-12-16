package speech

import "context"

// Client описывает интерфейс для распознавания речи.
type Client interface {
	// Transcribe отправляет аудиофайл на распознавание и возвращает текст.
	Transcribe(ctx context.Context, audioPath string) (string, error)
}
