package config

import (
	"fmt"
	"time"

	"github.com/spf13/viper"
)

// Config — основная структура конфигурации приложения
type Config struct {
	Server   ServerConfig   `mapstructure:"server"`
	Database DatabaseConfig `mapstructure:"database"`
	Speech   SpeechConfig   `mapstructure:"speech"`
	LLM      LLMConfig      `mapstructure:"llm"`
	Worker   WorkerConfig   `mapstructure:"worker"`
	Logger   LoggerConfig   `mapstructure:"logger"`
	Uploads  UploadsConfig  `mapstructure:"uploads"`
	Telegram TelegramConfig `mapstructure:"telegram"`
}

// ServerConfig — конфигурация сервера
type ServerConfig struct {
	Host string `mapstructure:"host"`
	Port int    `mapstructure:"port"`
}

// UploadsConfig — конфигурация хранилища загруженных файлов.
type UploadsConfig struct {
	Path      string `mapstructure:"path"`
	MaxSizeMB int    `mapstructure:"max_size_mb"`
}

// TelegramConfig — конфигурация Telegram-бота.
type TelegramConfig struct {
	Token string `mapstructure:"token"`
}

// DatabaseConfig — конфигурация базы данных
type DatabaseConfig struct {
	Host            string        `mapstructure:"host"`
	Port            int           `mapstructure:"port"`
	Name            string        `mapstructure:"name"`
	User            string        `mapstructure:"user"`
	Password        string        `mapstructure:"password"`
	SSLMode         string        `mapstructure:"sslmode"`
	MaxOpenConns    int           `mapstructure:"max_open_conns"`
	MaxIdleConns    int           `mapstructure:"max_idle_conns"`
	ConnMaxLifetime time.Duration `mapstructure:"conn_max_lifetime"`
}

// DSN возвращает строку подключения к базе данных
func (c *DatabaseConfig) DSN() string {
	return fmt.Sprintf(
		"host=%s port=%d dbname=%s user=%s password=%s sslmode=%s",
		c.Host, c.Port, c.Name, c.User, c.Password, c.SSLMode,
	)
}

// SpeechConfig — конфигурация speech-клиента
type SpeechConfig struct {
	Provider string        `mapstructure:"provider"`
	APIKey   string        `mapstructure:"api_key"`
	Timeout  time.Duration `mapstructure:"timeout"`
	Mock     MockSpeech    `mapstructure:"mock"`
	Local    LocalSpeech   `mapstructure:"local"`
}

// MockSpeech — настройки mock speech-клиента
type MockSpeech struct {
	Transcription string        `mapstructure:"transcription"`
	Delay         time.Duration `mapstructure:"delay"`
}

// LocalSpeech — настройки локального speech-клиента
type LocalSpeech struct {
	Engine    string `mapstructure:"engine"`
	ModelPath string `mapstructure:"model_path"`
}

// LLMConfig — конфигурация LLM-клиента
type LLMConfig struct {
	Provider string        `mapstructure:"provider"`
	APIKey   string        `mapstructure:"api_key"`
	Timeout  time.Duration `mapstructure:"timeout"`
	Mock     MockLLM       `mapstructure:"mock"`
	Ollama   OllamaLLM     `mapstructure:"ollama"`
}

// MockLLM — настройки mock LLM-клиента
type MockLLM struct {
	Summary      string `mapstructure:"summary"`
	ChatResponse string `mapstructure:"chat_response"`
}

// OllamaLLM — настройки Ollama LLM-клиента
type OllamaLLM struct {
	BaseURL string `mapstructure:"base_url"`
	Model   string `mapstructure:"model"`
}

// WorkerConfig — конфигурация worker pool
type WorkerConfig struct {
	MaxConcurrent int `mapstructure:"max_concurrent"`
	QueueSize     int `mapstructure:"queue_size"`
}

// LoggerConfig — конфигурация логгера
type LoggerConfig struct {
	Level  string `mapstructure:"level"`
	Format string `mapstructure:"format"`
}

// Load загружает конфигурацию из файла и переменных окружения
func Load(configPath string) (*Config, error) {
	viper.SetConfigFile(configPath)
	viper.SetConfigType("yaml")

	// Чтение переменных окружения
	viper.AutomaticEnv()

	// Переопределение значений из переменных окружения
	envBindings := map[string]string{
		"database.host":     "DATABASE_HOST",
		"database.port":     "DATABASE_PORT",
		"database.name":     "DATABASE_NAME",
		"database.user":     "DATABASE_USER",
		"database.password": "DATABASE_PASSWORD",
		"speech.api_key":    "SPEECH_API_KEY",
		"llm.api_key":       "LLM_API_KEY",
		"logger.level":      "LOG_LEVEL",
	}

	for key, env := range envBindings {
		if err := viper.BindEnv(key, env); err != nil {
			return nil, fmt.Errorf("failed to bind env %s to %s: %w", key, env, err)
		}
	}

	// Чтение конфигурационного файла
	if err := viper.ReadInConfig(); err != nil {
		return nil, fmt.Errorf("error reading config file: %w", err)
	}

	var cfg Config
	if err := viper.Unmarshal(&cfg); err != nil {
		return nil, fmt.Errorf("error unmarshaling config: %w", err)
	}

	// Валидация обязательных полей
	if err := validateConfig(&cfg); err != nil {
		return nil, fmt.Errorf("config validation failed: %w", err)
	}

	return &cfg, nil
}

// validateConfig проверяет обязательные поля конфигурации
func validateConfig(cfg *Config) error {
	if cfg.Database.Host == "" {
		return fmt.Errorf("database.host is required")
	}
	if cfg.Database.Name == "" {
		return fmt.Errorf("database.name is required")
	}
	if cfg.Worker.MaxConcurrent <= 0 {
		return fmt.Errorf("worker.max_concurrent must be greater than 0")
	}
	if cfg.Worker.QueueSize <= 0 {
		return fmt.Errorf("worker.queue_size must be greater than 0")
	}
	return nil
}
