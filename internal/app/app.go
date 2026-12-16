package app

import (
	"context"
	"fmt"
	"time"

	"github.com/jmoiron/sqlx"
	"go.uber.org/zap"

	httpapi "github.com/MartsinovichDanya/pgc_brief/internal/api/http"
	"github.com/MartsinovichDanya/pgc_brief/internal/auth"
	"github.com/MartsinovichDanya/pgc_brief/internal/config"
	"github.com/MartsinovichDanya/pgc_brief/internal/handler"
	"github.com/MartsinovichDanya/pgc_brief/internal/llm"
	"github.com/MartsinovichDanya/pgc_brief/internal/logger"
	"github.com/MartsinovichDanya/pgc_brief/internal/repository/postgres"
	"github.com/MartsinovichDanya/pgc_brief/internal/service"
	"github.com/MartsinovichDanya/pgc_brief/internal/speech"
	"github.com/MartsinovichDanya/pgc_brief/internal/worker"
)

// App представляет собранное приложение со всеми зависимостями.
type App struct {
	Config            *config.Config
	Logger            *zap.Logger
	DB                *sqlx.DB
	UserService       *service.UserService
	MeetingService    *service.MeetingService
	ProcessingService *service.ProcessingService
	ChatService       *service.ChatService
	WorkerPool        *worker.Pool
	HTTPServer        *httpapi.Server

	errCh chan error
}

// NewApp создаёт и настраивает приложение.
func NewApp(cfg *config.Config) (*App, error) {
	// Инициализация логгера
	log, err := logger.NewLogger(cfg.Logger.Level, cfg.Logger.Format)
	if err != nil {
		return nil, fmt.Errorf("failed to create logger: %w", err)
	}

	// Подключение к базе данных
	db, err := postgres.NewDB(&cfg.Database)
	if err != nil {
		log.Error("failed to connect to database", zap.Error(err))
		return nil, fmt.Errorf("failed to connect to database: %w", err)
	}
	log.Info("connected to database")

	// Создание репозиториев
	userRepo := postgres.NewUserRepo(db)
	meetingRepo := postgres.NewMeetingRepo(db)
	taskRepo := postgres.NewTaskRepo(db)
	transcriptionRepo := postgres.NewTranscriptionRepo(db)
	summaryRepo := postgres.NewSummaryRepo(db)
	chatRepo := postgres.NewChatMessageRepo(db)
	meetingTx := postgres.NewMeetingTaskTx(db)

	// Создание клиентов Speech и LLM
	speechClient, err := speech.NewClient(&cfg.Speech)
	if err != nil {
		log.Error("failed to create speech client", zap.Error(err))
		return nil, fmt.Errorf("failed to create speech client: %w", err)
	}
	log.Info("speech client created", zap.String("provider", cfg.Speech.Provider))

	llmClient, err := llm.NewClient(&cfg.LLM)
	if err != nil {
		log.Error("failed to create llm client", zap.Error(err))
		return nil, fmt.Errorf("failed to create llm client: %w", err)
	}
	log.Info("llm client created", zap.String("provider", cfg.LLM.Provider))

	// Создание сервисов
	userService := service.NewUserService(userRepo)
	meetingService := service.NewMeetingService(meetingRepo, taskRepo, meetingTx).WithLogger(log)
	processingService := service.NewProcessingService(
		taskRepo, meetingRepo, transcriptionRepo, summaryRepo, meetingTx,
		speechClient, llmClient,
	).WithLogger(log)
	chatService := service.NewChatService(
		meetingRepo, transcriptionRepo, summaryRepo, chatRepo, llmClient,
	)

	// Создание worker pool
	workerPool := worker.NewPool(
		cfg.Worker.MaxConcurrent,
		cfg.Worker.QueueSize,
		processingService,
		taskRepo,
		meetingTx,
		log,
	)

	dispatcher := handler.NewDispatcher(
		userService, meetingService, processingService, chatService, workerPool,
		transcriptionRepo, summaryRepo,
	)

	tokenManager, err := auth.NewTokenManager(cfg.Auth.JWTSecret, cfg.Auth.TokenTTL)
	if err != nil {
		log.Error("failed to create token manager", zap.Error(err))
		return nil, fmt.Errorf("failed to create token manager: %w", err)
	}

	// Создание HTTP сервера
	httpServer := httpapi.NewServer(
		cfg.Server.Host,
		cfg.Server.Port,
		dispatcher,
		log,
		tokenManager,
		cfg.Auth.BotSecret,
		cfg.Uploads.Path,
		cfg.Uploads.MaxSizeMB,
	)

	return &App{
		Config:            cfg,
		Logger:            log,
		DB:                db,
		UserService:       userService,
		MeetingService:    meetingService,
		ProcessingService: processingService,
		ChatService:       chatService,
		WorkerPool:        workerPool,
		HTTPServer:        httpServer,
		errCh:             make(chan error, 1),
	}, nil
}

// Err возвращает канал критических ошибок, возникших во время работы фоновых компонентов.
func (a *App) Err() <-chan error {
	return a.errCh
}

// Start запускает приложение.
func (a *App) Start(ctx context.Context) error {
	a.Logger.Info("starting application")

	// Синхронно занимаем порт до запуска воркеров, чтобы сразу вернуть ошибку при занятом порте.
	ln, err := a.HTTPServer.Listen()
	if err != nil {
		return fmt.Errorf("failed to start HTTP server: %w", err)
	}

	a.WorkerPool.Start()

	if recoverErr := a.WorkerPool.RecoverPendingTasks(ctx); recoverErr != nil {
		a.Logger.Error("failed to recover pending tasks", zap.Error(recoverErr))
	}

	go func() {
		if serveErr := a.HTTPServer.Serve(ln); serveErr != nil {
			a.Logger.Error("HTTP server error", zap.Error(serveErr))
			select {
			case a.errCh <- serveErr:
			default:
			}
		}
	}()

	a.Logger.Info("application started successfully")
	return nil
}

// Shutdown корректно завершает работу приложения.
func (a *App) Shutdown() {
	a.Logger.Info("shutting down application")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if shutdownErr := a.HTTPServer.Shutdown(shutdownCtx); shutdownErr != nil {
		a.Logger.Error("failed to shutdown HTTP server", zap.Error(shutdownErr))
	}

	a.WorkerPool.Shutdown()

	if dbCloseErr := a.DB.Close(); dbCloseErr != nil {
		a.Logger.Error("failed to close database connection", zap.Error(dbCloseErr))
	}

	a.Logger.Info("application shutdown complete")
}
