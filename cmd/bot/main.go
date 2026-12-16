package main

import (
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"go.uber.org/zap"

	"github.com/MartsinovichDanya/pgc_brief/internal/bot"
	"github.com/MartsinovichDanya/pgc_brief/internal/config"
	"github.com/MartsinovichDanya/pgc_brief/internal/logger"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	configPath := "configs/config.yaml"
	if envPath, ok := os.LookupEnv("CONFIG_PATH"); ok {
		configPath = envPath
	}

	// Загрузка конфигурации
	cfg, err := config.LoadTelegram(configPath)
	if err != nil {
		return fmt.Errorf("failed to load config: %w", err)
	}

	// Инициализация логгера
	log, err := logger.NewLogger(cfg.Logger.Level, cfg.Logger.Format)
	if err != nil {
		return fmt.Errorf("failed to create logger: %w", err)
	}
	defer func() {
		_ = log.Sync()
	}()

	// Создание бота
	telegramBot, err := bot.NewTelegramBot(cfg.Telegram.Token, cfg.Telegram.ServiceURL, cfg.Telegram.ServiceSecret, log)
	if err != nil {
		return fmt.Errorf("failed to create telegram bot: %w", err)
	}

	// Запуск бота в горутине
	go telegramBot.Start()

	log.Info("telegram bot started successfully",
		zap.String("service_url", cfg.Telegram.ServiceURL),
	)

	// Ожидание сигнала завершения
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	sig := <-quit

	log.Info("received shutdown signal", zap.String("signal", sig.String()))

	// Остановка бота
	telegramBot.Stop()

	log.Info("telegram bot shutdown complete")

	return nil
}
