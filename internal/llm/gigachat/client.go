package gigachat

import (
	"context"
	"fmt"
	"net/http"
	"time"
)

// Client — реализация llm.Client для GigaChat API.
type Client struct {
	apiKey     string
	httpClient *http.Client
}

// NewClient создаёт новый клиент GigaChat.
func NewClient(apiKey string, timeout time.Duration) (*Client, error) {
	if apiKey == "" {
		return nil, fmt.Errorf("gigachat api key is required")
	}

	return &Client{
		apiKey: apiKey,
		httpClient: &http.Client{
			Timeout: timeout,
		},
	}, nil
}

// Summarize формирует краткую выжимку через GigaChat.
// TODO: Реализовать полноценную интеграцию при наличии доступа к API.
//
//nolint:revive // ctx will be used in future implementation
func (c *Client) Summarize(ctx context.Context, text string) (string, error) {
	return "", fmt.Errorf("gigachat integration not implemented: %w", ErrNotImplemented)
}

// Chat отвечает на вопрос через GigaChat.
// TODO: Реализовать полноценную интеграцию при наличии доступа к API.
//
//nolint:revive // ctx will be used in future implementation
func (c *Client) Chat(ctx context.Context, contextText, question string) (string, error) {
	return "", fmt.Errorf("gigachat integration not implemented: %w", ErrNotImplemented)
}

// ErrNotImplemented — ошибка нереализованной функциональности.
var ErrNotImplemented = fmt.Errorf("not implemented")
