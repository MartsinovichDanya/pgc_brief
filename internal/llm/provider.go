package llm

import (
	"fmt"

	"github.com/MartsinovichDanya/pgc_brief/internal/config"
	"github.com/MartsinovichDanya/pgc_brief/internal/llm/gigachat"
	"github.com/MartsinovichDanya/pgc_brief/internal/llm/mock"
	"github.com/MartsinovichDanya/pgc_brief/internal/llm/ollama"
)

// NewClient создаёт LLM-клиент на основе конфигурации.
func NewClient(cfg *config.LLMConfig) (Client, error) {
	switch cfg.Provider {
	case "mock":
		return mock.NewClient(cfg.Mock.Summary, cfg.Mock.ChatResponse), nil
	case "gigachat":
		return gigachat.NewClient(cfg.APIKey, cfg.Timeout)
	case "ollama":
		return ollama.NewClient(cfg.Ollama.BaseURL, cfg.Ollama.Model, cfg.Timeout)
	default:
		return nil, fmt.Errorf("unknown llm provider: %s", cfg.Provider)
	}
}
