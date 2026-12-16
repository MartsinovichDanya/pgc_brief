package mock

import (
	"context"
	"fmt"
	"time"
)

// Client — тестовая реализация speech.Client.
type Client struct {
	transcription string
	delay         time.Duration
}

// NewClient создаёт новый mock speech-клиент.
func NewClient(transcription string, delay time.Duration) *Client {
	return &Client{
		transcription: transcription,
		delay:         delay,
	}
}

// Transcribe имитирует распознавание речи с задержкой.
func (c *Client) Transcribe(ctx context.Context, audioPath string) (string, error) {
	// Имитация задержки обработки
	if c.delay > 0 {
		select {
		case <-ctx.Done():
			return "", fmt.Errorf("transcription cancelled: %w", ctx.Err())
		case <-time.After(c.delay):
		}
	}

	if audioPath == "" {
		return "", fmt.Errorf("audio path is empty")
	}

	return c.transcription, nil
}
