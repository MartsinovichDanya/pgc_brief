package http

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	chimiddleware "github.com/go-chi/chi/v5/middleware"
	httpSwagger "github.com/swaggo/http-swagger"
	"go.uber.org/zap"

	// for swagger
	_ "github.com/MartsinovichDanya/pgc_brief/docs"
	"github.com/MartsinovichDanya/pgc_brief/internal/handler"
)

// Server — HTTP сервер приложения.
type Server struct {
	httpServer *http.Server
	router     *chi.Mux
	logger     *zap.Logger
}

// NewServer создаёт новый HTTP сервер.
func NewServer(host string, port int, dispatcher *handler.Dispatcher, logger *zap.Logger, uploadsDir string) *Server {
	s := &Server{
		router: chi.NewRouter(),
		logger: logger,
	}

	// Middleware
	s.router.Use(chimiddleware.RequestID)
	s.router.Use(loggingMiddleware(logger))
	s.router.Use(recoveryMiddleware(logger))
	s.router.Use(chimiddleware.Timeout(60 * time.Second))

	// Регистрация маршрутов
	s.registerRoutes(dispatcher, uploadsDir)

	// HTTP сервер
	s.httpServer = &http.Server{
		Addr:         fmt.Sprintf("%s:%d", host, port),
		Handler:      s.router,
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 60 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	return s
}

// Start запускает HTTP сервер.
func (s *Server) Start() error {
	s.logger.Info("starting HTTP server", zap.String("addr", s.httpServer.Addr))
	if err := s.httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		return fmt.Errorf("HTTP server error: %w", err)
	}
	return nil
}

// Shutdown корректно завершает работу HTTP сервера.
func (s *Server) Shutdown(ctx context.Context) error {
	s.logger.Info("shutting down HTTP server")
	if err := s.httpServer.Shutdown(ctx); err != nil {
		return fmt.Errorf("HTTP server shutdown error: %w", err)
	}
	return nil
}

// registerRoutes регистрирует все маршруты API.
func (s *Server) registerRoutes(dispatcher *handler.Dispatcher, uploadsDir string) {
	h := NewHandlers(dispatcher, s.logger, uploadsDir)

	// Swagger UI
	s.router.Get("/swagger/*", httpSwagger.Handler(httpSwagger.URL("/swagger/doc.json")))

	s.router.Route("/api", func(r chi.Router) {
		// Пользователи
		r.Post("/users/start", h.HandleStart)

		// Встречи
		r.Post("/meetings/load", h.HandleLoad)
		r.Get("/meetings", h.HandleList)
		r.Get("/meetings/search", h.HandleSearch)
		r.Get("/meetings/{id}", h.HandleGet)
		r.Get("/meetings/{id}/status", h.HandleStatus)
		r.Get("/meetings/{id}/transcription", h.HandleGetTranscription)
		r.Get("/meetings/{id}/export", h.HandleExport)
		r.Post("/meetings/{id}/retry", h.HandleRetry)
		r.Delete("/meetings/{id}", h.HandleDelete)
		r.Patch("/meetings/{id}", h.HandleRename)

		// Чат
		r.Post("/chat", h.HandleChat)

		// Health check
		r.Get("/health", h.HandleHealth)
	})
}
