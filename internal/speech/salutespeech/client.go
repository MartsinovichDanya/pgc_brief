package salutespeech

import (
	"context"
	"fmt"
	"net/http"
	"time"
)

// Client — реализация speech.Client для SaluteSpeech API.
type Client struct {
	apiKey     string
	baseURL    string
	httpClient *http.Client
}

// NewClient создаёт новый клиент SaluteSpeech.
func NewClient(apiKey string, timeout time.Duration) (*Client, error) {
	if apiKey == "" {
		return nil, fmt.Errorf("salutespeech api key is required")
	}

	return &Client{
		apiKey:  apiKey,
		baseURL: "https://smartspeech.sber.ru/rest/v1",
		httpClient: &http.Client{
			Timeout: timeout,
		},
	}, nil
}

// Transcribe отправляет аудиофайл в SaluteSpeech API для распознавания.
// TODO: Реализовать полноценную интеграцию при наличии доступа к API.
//
//nolint:revive // ctx will be used in future implementation
func (c *Client) Transcribe(ctx context.Context, audioPath string) (string, error) {
	return "", fmt.Errorf("salutespeech integration not implemented: %w", ErrNotImplemented)
}

// ErrNotImplemented — ошибка нереализованной функциональности.
var ErrNotImplemented = fmt.Errorf("not implemented")
