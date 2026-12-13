package http

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	chimiddleware "github.com/go-chi/chi/v5/middleware"
	httpSwagger "github.com/swaggo/http-swagger"
	"go.uber.org/zap"

	// for swagger
	_ "github.com/MartsinovichDanya/pgc_brief/docs"
	"github.com/MartsinovichDanya/pgc_brief/internal/auth"
	"github.com/MartsinovichDanya/pgc_brief/internal/handler"
)

// Server — HTTP сервер приложения.
type Server struct {
	httpServer *http.Server
	router     *chi.Mux
	logger     *zap.Logger
}

// NewServer создаёт новый HTTP сервер.
func NewServer(
	host string,
	port int,
	dispatcher *handler.Dispatcher,
	logger *zap.Logger,
	tokenManager *auth.TokenManager,
	botSecret string,
	uploadsDir string,
	maxUploadSizeMB int,
) *Server {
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
	s.registerRoutes(dispatcher, tokenManager, botSecret, uploadsDir, maxUploadSizeMB)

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

// Listen открывает TCP-сокет для HTTP сервера.
func (s *Server) Listen() (net.Listener, error) {
	ln, err := net.Listen("tcp", s.httpServer.Addr)
	if err != nil {
		return nil, fmt.Errorf("HTTP server listen %s: %w", s.httpServer.Addr, err)
	}
	return ln, nil
}

// Serve запускает обработку запросов на открытом listener.
func (s *Server) Serve(ln net.Listener) error {
	s.logger.Info("starting HTTP server", zap.String("addr", ln.Addr().String()))
	if err := s.httpServer.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("HTTP server error: %w", err)
	}
	return nil
}

// Start запускает HTTP сервер (блокирующий вызов).
func (s *Server) Start() error {
	ln, err := s.Listen()
	if err != nil {
		return err
	}
	return s.Serve(ln)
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
func (s *Server) registerRoutes(
	dispatcher *handler.Dispatcher,
	tokenManager *auth.TokenManager,
	botSecret string,
	uploadsDir string,
	maxUploadSizeMB int,
) {
	h := NewHandlers(dispatcher, s.logger, tokenManager, botSecret, uploadsDir, maxUploadSizeMB)

	// Swagger UI
	s.router.Get("/swagger/*", httpSwagger.Handler(httpSwagger.URL("/swagger/doc.json")))

	s.router.Route("/api", func(r chi.Router) {
		// Публичные маршруты
		r.Get("/health", h.HandleHealth)
		r.Post("/auth/register", h.HandleRegister)
		r.Post("/auth/login", h.HandleLogin)
		r.Post("/auth/telegram", h.HandleTelegramAuth)

		// Защищённые маршруты (требуют валидный Bearer JWT)
		r.Group(func(protected chi.Router) {
			protected.Use(authMiddleware(tokenManager, s.logger))

			// Встречи
			protected.Post("/meetings/load", h.HandleLoad)
			protected.Get("/meetings", h.HandleList)
			protected.Get("/meetings/search", h.HandleSearch)
			protected.Get("/meetings/{id}", h.HandleGet)
			protected.Get("/meetings/{id}/status", h.HandleStatus)
			protected.Get("/meetings/{id}/transcription", h.HandleGetTranscription)
			protected.Get("/meetings/{id}/export", h.HandleExport)
			protected.Post("/meetings/{id}/retry", h.HandleRetry)
			protected.Delete("/meetings/{id}", h.HandleDelete)
			protected.Patch("/meetings/{id}", h.HandleRename)

			// Чат
			protected.Post("/chat", h.HandleChat)
		})
	})
}
