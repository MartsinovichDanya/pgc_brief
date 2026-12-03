package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"go.uber.org/zap"

	"github.com/MartsinovichDanya/pgc_brief/internal/app"
	"github.com/MartsinovichDanya/pgc_brief/internal/config"
)

func main() {
	// Загрузка конфигурации
	cfg, err := config.Load("configs/config.yaml")
	if err != nil {
		// Используем стандартный логгер, так как наш ещё не инициализирован
		panic("failed to load config: " + err.Error())
	}

	// Создание приложения
	application, err := app.NewApp(cfg)
	if err != nil {
		panic("failed to create application: " + err.Error())
	}

	// Запуск приложения
	ctx := context.Background()
	if err := application.Start(ctx); err != nil {
		application.Logger.Error("failed to start application", zap.Error(err))
		os.Exit(1)
	}

	// Ожидание сигнала завершения
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	sig := <-quit

	application.Logger.Info("received shutdown signal", zap.String("signal", sig.String()))

	// Graceful shutdown
	application.Shutdown()
}
