package config

import (
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/spf13/viper"
)

// Config — основная структура конфигурации приложения
type Config struct {
	Server   ServerConfig   `mapstructure:"server"`
	Auth     AuthConfig     `mapstructure:"auth"`
	Database DatabaseConfig `mapstructure:"database"`
	Speech   SpeechConfig   `mapstructure:"speech"`
	LLM      LLMConfig      `mapstructure:"llm"`
	Worker   WorkerConfig   `mapstructure:"worker"`
	Logger   LoggerConfig   `mapstructure:"logger"`
	Uploads  UploadsConfig  `mapstructure:"uploads"`
}

// AuthConfig — конфигурация аутентификации и JWT.
type AuthConfig struct {
	JWTSecret string        `mapstructure:"jwt_secret"`
	TokenTTL  time.Duration `mapstructure:"token_ttl"`
	BotSecret string        `mapstructure:"bot_secret"`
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
// SpeechConfig — конфигурация speech-клиента
type SpeechConfig struct {
	Provider     string             `mapstructure:"provider"`
	Timeout      time.Duration      `mapstructure:"timeout"`
	Mock         MockSpeech         `mapstructure:"mock"`
	Local        LocalSpeech        `mapstructure:"local"`
	SaluteSpeech SaluteSpeechConfig `mapstructure:"salutespeech"`
}

// SaluteSpeechConfig — настройки SaluteSpeech-клиента
type SaluteSpeechConfig struct {
	APIKey  string `mapstructure:"api_key"`
	Scope   string `mapstructure:"scope"`
	BaseURL string `mapstructure:"base_url"`
	CACert  string `mapstructure:"ca_cert"`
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
	Timeout  time.Duration `mapstructure:"timeout"`
	Mock     MockLLM       `mapstructure:"mock"`
	Ollama   OllamaLLM     `mapstructure:"ollama"`
	GigaChat GigaChatLLM   `mapstructure:"gigachat"`
}

// GigaChatLLM — настройки GigaChat LLM-клиента
type GigaChatLLM struct {
	APIKey  string `mapstructure:"api_key"`
	Scope   string `mapstructure:"scope"`
	Model   string `mapstructure:"model"`
	BaseURL string `mapstructure:"base_url"`
	CACert  string `mapstructure:"ca_cert"`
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

// Load загружает конфигурацию из файла (если указан) и переменных окружения
func Load(configPath string) (*Config, error) {
	v := viper.New()
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	v.AutomaticEnv()

	if configPath != "" {
		v.SetConfigFile(configPath)
		v.SetConfigType("yaml")
		if err := v.ReadInConfig(); err != nil {
			return nil, fmt.Errorf("error reading config file: %w", err)
		}
	}

	var cfg Config
	if err := bindEnvs(v, &cfg); err != nil {
		return nil, fmt.Errorf("failed to bind env variables: %w", err)
	}

	// Алиасы для совместимости с короткими ENV-переменными
	envAliases := map[string][]string{
		"logger.level":                 {"LOGGER_LEVEL", "LOG_LEVEL"},
		"speech.salutespeech.api_key":  {"SPEECH_SALUTESPEECH_API_KEY", "SALUTESPEECH_API_KEY", "SPEECH_API_KEY"},
		"speech.salutespeech.scope":    {"SPEECH_SALUTESPEECH_SCOPE", "SALUTESPEECH_SCOPE"},
		"speech.salutespeech.base_url": {"SPEECH_SALUTESPEECH_BASE_URL", "SALUTESPEECH_BASE_URL"},
		"speech.salutespeech.ca_cert":  {"SPEECH_SALUTESPEECH_CA_CERT", "SALUTESPEECH_CA_CERT"},
		"llm.gigachat.api_key":         {"LLM_GIGACHAT_API_KEY", "GIGACHAT_API_KEY", "LLM_API_KEY"},
		"llm.gigachat.scope":           {"LLM_GIGACHAT_SCOPE", "GIGACHAT_SCOPE"},
		"llm.gigachat.model":           {"LLM_GIGACHAT_MODEL", "GIGACHAT_MODEL"},
		"llm.gigachat.base_url":        {"LLM_GIGACHAT_BASE_URL", "GIGACHAT_BASE_URL"},
		"llm.gigachat.ca_cert":         {"LLM_GIGACHAT_CA_CERT", "GIGACHAT_CA_CERT"},
		"auth.jwt_secret":              {"AUTH_JWT_SECRET", "JWT_SECRET"},
		"auth.bot_secret":              {"AUTH_BOT_SECRET", "BOT_SECRET", "TELEGRAM_SERVICE_SECRET"},
	}
	for key, envs := range envAliases {
		if err := v.BindEnv(append([]string{key}, envs...)...); err != nil {
			return nil, fmt.Errorf("failed to bind %s env: %w", key, err)
		}
	}

	if err := v.Unmarshal(&cfg); err != nil {
		return nil, fmt.Errorf("error unmarshaling config: %w", err)
	}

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
	if cfg.Auth.JWTSecret == "" {
		return fmt.Errorf("auth.jwt_secret is required")
	}
	if cfg.Auth.TokenTTL <= 0 {
		cfg.Auth.TokenTTL = 24 * time.Hour
	}
	if cfg.Auth.BotSecret == "" {
		return fmt.Errorf("auth.bot_secret is required")
	}
	if cfg.Uploads.MaxSizeMB <= 0 {
		cfg.Uploads.MaxSizeMB = 100
	}
	return nil
}

// bindEnvs рекурсивно регистрирует все поля структуры (по тегам mapstructure) в Viper,
// чтобы Unmarshal читал значения из ENV даже если ключ не задан в YAML-файле.
func bindEnvs(v *viper.Viper, iface any, parts ...string) error {
	t := reflect.TypeOf(iface)
	if t.Kind() == reflect.Ptr {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return nil
	}

	for i := 0; i < t.NumField(); i++ {
		field := t.Field(i)
		if !field.IsExported() {
			continue
		}

		tag := field.Tag.Get("mapstructure")
		if tag == "-" {
			continue
		}

		name, opts, _ := strings.Cut(tag, ",")
		if name == "" && !strings.Contains(opts, "squash") {
			name = strings.ToLower(field.Name)
		}

		nextParts := parts
		if name != "" {
			nextParts = append(append([]string(nil), parts...), name)
		}

		ft := field.Type
		if ft.Kind() == reflect.Ptr {
			ft = ft.Elem()
		}

		if ft.Kind() == reflect.Struct && ft != reflect.TypeOf(time.Time{}) {
			if err := bindEnvs(v, reflect.New(ft).Interface(), nextParts...); err != nil {
				return err
			}
			continue
		}

		if len(nextParts) > 0 {
			key := strings.Join(nextParts, ".")
			if err := v.BindEnv(key); err != nil {
				return fmt.Errorf("bind env %s: %w", key, err)
			}
		}
	}

	return nil
}
