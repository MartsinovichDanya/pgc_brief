package speech

import (
	"fmt"

	"github.com/MartsinovichDanya/pgc_brief/internal/config"
	"github.com/MartsinovichDanya/pgc_brief/internal/speech/local"
	"github.com/MartsinovichDanya/pgc_brief/internal/speech/mock"
	"github.com/MartsinovichDanya/pgc_brief/internal/speech/salutespeech"
)

// NewClient создаёт speech-клиент на основе конфигурации.
func NewClient(cfg *config.SpeechConfig) (Client, error) {
	switch cfg.Provider {
	case "mock":
		return mock.NewClient(cfg.Mock.Transcription, cfg.Mock.Delay), nil
	case "salutespeech":
		return salutespeech.NewClient(
			cfg.SaluteSpeech.APIKey,
			cfg.SaluteSpeech.Scope,
			cfg.SaluteSpeech.BaseURL,
			cfg.SaluteSpeech.CACert,
			cfg.Timeout,
		)
	case "local":
		return local.NewClient(cfg.Local.Engine, cfg.Local.ModelPath)
	default:
		return nil, fmt.Errorf("unknown speech provider: %s", cfg.Provider)
	}
}
