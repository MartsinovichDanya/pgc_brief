package mock

import (
	"context"
	"fmt"
)

// Client — тестовая реализация llm.Client.
type Client struct {
	summary      string
	chatResponse string
}

// NewClient создаёт новый mock LLM-клиент.
func NewClient(summary, chatResponse string) *Client {
	return &Client{
		summary:      summary,
		chatResponse: chatResponse,
	}
}

// Summarize возвращает заранее подготовленную выжимку.
func (c *Client) Summarize(ctx context.Context, text string) (string, error) {
	if text == "" {
		return "", fmt.Errorf("text is empty")
	}

	select {
	case <-ctx.Done():
		return "", fmt.Errorf("summarization cancelled: %w", ctx.Err())
	default:
	}

	return c.summary, nil
}

// Chat возвращает заранее подготовленный ответ.
//
//nolint:revive // contextText validation added for future use
func (c *Client) Chat(ctx context.Context, contextText, question string) (string, error) {
	if question == "" {
		return "", fmt.Errorf("question is empty")
	}

	select {
	case <-ctx.Done():
		return "", fmt.Errorf("chat cancelled: %w", ctx.Err())
	default:
	}

	// contextText будет использоваться для формирования контекстного ответа
	_ = contextText // явно показываем, что параметр зарезервирован

	return c.chatResponse, nil
}
