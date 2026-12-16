package llm

import "context"

// Client описывает интерфейс для работы с LLM.
type Client interface {
	// Summarize формирует краткую выжимку по тексту.
	Summarize(ctx context.Context, text string) (string, error)

	// Chat отвечает на вопрос пользователя по переданному контексту.
	Chat(ctx context.Context, contextText, question string) (string, error)
}
