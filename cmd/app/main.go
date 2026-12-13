// @title           PGC Brief API
// @version         1.0
// @description     API для умного помощника конспектирования встреч
// @host            localhost:8080
// @BasePath        /api
// @query.collection.format multi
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
	configPath := "configs/config.yaml"
	if envPath, ok := os.LookupEnv("CONFIG_PATH"); ok {
		configPath = envPath
	}

	// Загрузка конфигурации
	cfg, err := config.Load(configPath)
	if err != nil {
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
		application.Shutdown()
		os.Exit(1)
	}

	// Ожидание сигнала завершения или критической ошибки сервера
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)

	exitCode := 0
	select {
	case sig := <-quit:
		application.Logger.Info("received shutdown signal", zap.String("signal", sig.String()))
	case srvErr := <-application.Err():
		application.Logger.Error("application stopped due to runtime error", zap.Error(srvErr))
		exitCode = 1
	}

	// Graceful shutdown
	application.Shutdown()
	if exitCode != 0 {
		os.Exit(exitCode)
	}
}
