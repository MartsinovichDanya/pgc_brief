package local

import (
	"context"
	"fmt"
)

// Client — реализация speech.Client для локального распознавания речи.
type Client struct {
	engine    string
	modelPath string
}

// NewClient создаёт новый клиент локального распознавания.
func NewClient(engine, modelPath string) (*Client, error) {
	if modelPath == "" {
		return nil, fmt.Errorf("model path is required for local speech recognition")
	}

	return &Client{
		engine:    engine,
		modelPath: modelPath,
	}, nil
}

// Transcribe выполняет локальное распознавание речи.
// TODO: Реализовать интеграцию с Whisper или Vosk.
//
//nolint:revive // ctx will be used in future implementation
func (c *Client) Transcribe(ctx context.Context, audioPath string) (string, error) {
	return "", fmt.Errorf("local speech recognition not implemented for engine %s: %w", c.engine, ErrNotImplemented)
}

// ErrNotImplemented — ошибка нереализованной функциональности.
var ErrNotImplemented = fmt.Errorf("not implemented")
