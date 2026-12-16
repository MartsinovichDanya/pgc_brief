package config

import (
	"fmt"
	"strings"

	"github.com/spf13/viper"
)

// BotConfig — полная конфигурация приложения Telegram-бота.
type BotConfig struct {
	Telegram TelegramConfig `mapstructure:"telegram"`
	Logger   LoggerConfig   `mapstructure:"logger"`
}

// TelegramConfig — настройки подключения Telegram-бота.
type TelegramConfig struct {
	Token         string `mapstructure:"token"`
	ServiceURL    string `mapstructure:"service_url"`
	ServiceSecret string `mapstructure:"service_secret"`
}

// LoadTelegram загружает конфигурацию Telegram-бота из YAML-файла (если путь указан) и ENV.
func LoadTelegram(configPath string) (*BotConfig, error) {
	v := viper.New()
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	v.AutomaticEnv()

	if configPath != "" {
		v.SetConfigFile(configPath)
		v.SetConfigType("yaml")
		if err := v.ReadInConfig(); err != nil {
			return nil, fmt.Errorf("error reading telegram config file: %w", err)
		}
	}

	var cfg BotConfig
	if err := bindEnvs(v, &cfg); err != nil {
		return nil, fmt.Errorf("failed to bind telegram env variables: %w", err)
	}

	// Обратная совместимость с LOG_LEVEL наряду с LOGGER_LEVEL
	if err := v.BindEnv("logger.level", "LOGGER_LEVEL", "LOG_LEVEL"); err != nil {
		return nil, fmt.Errorf("failed to bind logger.level env: %w", err)
	}

	if err := v.BindEnv("telegram.service_secret", "TELEGRAM_SERVICE_SECRET", "AUTH_BOT_SECRET", "BOT_SECRET"); err != nil {
		return nil, fmt.Errorf("failed to bind telegram.service_secret env: %w", err)
	}

	if err := v.Unmarshal(&cfg); err != nil {
		return nil, fmt.Errorf("error unmarshaling telegram config: %w", err)
	}

	if err := validateBotConfig(&cfg); err != nil {
		return nil, fmt.Errorf("telegram config validation failed: %w", err)
	}

	return &cfg, nil
}

func validateBotConfig(cfg *BotConfig) error {
	if cfg.Telegram.Token == "" {
		return fmt.Errorf("telegram.token is required (set telegram.token in config or TELEGRAM_TOKEN env)")
	}
	if cfg.Telegram.ServiceURL == "" {
		return fmt.Errorf("telegram.service_url is required (set telegram.service_url in config or TELEGRAM_SERVICE_URL env)")
	}
	if cfg.Telegram.ServiceSecret == "" {
		return fmt.Errorf("telegram.service_secret is required (set telegram.service_secret in config or TELEGRAM_SERVICE_SECRET env)")
	}
	return nil
}
