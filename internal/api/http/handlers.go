package http

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/MartsinovichDanya/pgc_brief/internal/domain"
	"github.com/MartsinovichDanya/pgc_brief/internal/handler"
)

// Handlers — HTTP хендлеры API.
type Handlers struct {
	dispatcher *handler.Dispatcher
	logger     *zap.Logger
	uploadsDir string
}

// NewHandlers создаёт новый обработчик HTTP запросов.
func NewHandlers(dispatcher *handler.Dispatcher, logger *zap.Logger, uploadsDir string) *Handlers {
	return &Handlers{
		dispatcher: dispatcher,
		logger:     logger,
		uploadsDir: uploadsDir,
	}
}

// --- Request/Response структуры ---

// StartRequest — запрос на регистрацию пользователя.
type StartRequest struct {
	UserID string `json:"user_id"`
	Source string `json:"source"`
}

// ListRequest — параметры списка встреч.
type ListRequest struct {
	UserID string `json:"user_id"`
	Limit  int    `json:"limit"`
	Offset int    `json:"offset"`
}

// ChatRequest — запрос к чату.
type ChatRequest struct {
	UserID    string  `json:"user_id"`
	MeetingID *string `json:"meeting_id"` // nil — вопрос ко всем встречам
	Question  string  `json:"question"`
}

// ErrorResponse — структура ошибки.
type ErrorResponse struct {
	Error string `json:"error"`
}

// ExportRequest — запрос на экспорт.
type ExportRequest struct {
	UserID     string `json:"user_id"`
	OutputPath string `json:"output_path"`
}

// TranscriptionResponse — ответ с транскрипцией.
type TranscriptionResponse struct {
	Meeting       *domain.Meeting       `json:"meeting"`
	Transcription *domain.Transcription `json:"transcription"`
	Summary       *domain.Summary       `json:"summary"`
}

// --- Хендлеры ---

// HandleHealth — проверка работоспособности.

//nolint:revive // r parameter is required by http.Handler interface
func (h *Handlers) HandleHealth(w http.ResponseWriter, r *http.Request) {
	respondJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// HandleStart — регистрация пользователя.
func (h *Handlers) HandleStart(w http.ResponseWriter, r *http.Request) {
	var req StartRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	if req.UserID == "" {
		respondError(w, http.StatusBadRequest, "user_id is required")
		return
	}

	if req.Source == "" {
		req.Source = domain.UserSourceCLI
	}

	user, err := h.dispatcher.HandleStart(r.Context(), req.UserID, req.Source)
	if err != nil {
		h.logger.Error("handle start failed", zap.Error(err))
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}

	respondJSON(w, http.StatusOK, user)
}

// HandleLoad — загрузка файла для обработки.
func (h *Handlers) HandleLoad(w http.ResponseWriter, r *http.Request) {
	// Ограничение размера файла (100 MB)
	r.Body = http.MaxBytesReader(w, r.Body, 100<<20)

	if parseErr := r.ParseMultipartForm(100 << 20); parseErr != nil {
		respondError(w, http.StatusBadRequest, "failed to parse multipart form: file too large or invalid format")
		return
	}

	userID := r.FormValue("user_id")
	if userID == "" {
		respondError(w, http.StatusBadRequest, "user_id is required")
		return
	}

	file, header, fileErr := r.FormFile("file")
	if fileErr != nil {
		respondError(w, http.StatusBadRequest, "file is required")
		return
	}
	defer file.Close()

	// Создаём директорию для загрузок, если её нет
	if mkdirErr := os.MkdirAll(h.uploadsDir, 0o755); mkdirErr != nil {
		h.logger.Error("failed to create uploads directory", zap.Error(mkdirErr))
		respondError(w, http.StatusInternalServerError, "failed to create uploads directory")
		return
	}

	// Генерируем уникальное имя файла
	ext := filepath.Ext(header.Filename)
	uniqueName := uuid.New().String() + ext
	filePath := filepath.Join(h.uploadsDir, uniqueName)

	// Сохраняем файл на диск
	dst, createErr := os.Create(filePath)
	if createErr != nil {
		h.logger.Error("failed to create file", zap.Error(createErr))
		respondError(w, http.StatusInternalServerError, "failed to save file")
		return
	}
	defer dst.Close()

	if _, copyErr := io.Copy(dst, file); copyErr != nil {
		h.logger.Error("failed to write file", zap.Error(copyErr))
		respondError(w, http.StatusInternalServerError, "failed to save file")
		return
	}

	h.logger.Info("file uploaded",
		zap.String("user_id", userID),
		zap.String("original_name", header.Filename),
		zap.String("saved_path", filePath),
		zap.Int64("size", header.Size),
	)

	// Создаём встречу и задачу
	meeting, task, loadErr := h.dispatcher.HandleLoad(r.Context(), userID, filePath)
	if loadErr != nil {
		h.logger.Error("handle load failed", zap.Error(loadErr))
		respondError(w, http.StatusInternalServerError, loadErr.Error())
		return
	}

	respondJSON(w, http.StatusCreated, map[string]interface{}{
		"meeting": meeting,
		"task":    task,
	})
}

// HandleList — список встреч.
func (h *Handlers) HandleList(w http.ResponseWriter, r *http.Request) {
	userID := r.URL.Query().Get("user_id")
	if userID == "" {
		respondError(w, http.StatusBadRequest, "user_id is required")
		return
	}

	meetings, total, err := h.dispatcher.HandleList(r.Context(), userID, 20, 0)
	if err != nil {
		h.logger.Error("handle list failed", zap.Error(err))
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}

	respondJSON(w, http.StatusOK, map[string]any{
		"meetings": meetings,
		"total":    total,
	})
}

// HandleGet — получить встречу.
func (h *Handlers) HandleGet(w http.ResponseWriter, r *http.Request) {
	meetingID := chi.URLParam(r, "id")
	userID := r.URL.Query().Get("user_id")

	if userID == "" {
		respondError(w, http.StatusBadRequest, "user_id is required")
		return
	}

	meeting, err := h.dispatcher.HandleGet(r.Context(), userID, meetingID)
	if err != nil {
		if errors.Is(err, domain.ErrAccessDenied) {
			respondError(w, http.StatusForbidden, err.Error())
			return
		}
		if errors.Is(err, domain.ErrNotFound) {
			respondError(w, http.StatusNotFound, err.Error())
			return
		}
		h.logger.Error("handle get failed", zap.Error(err))
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}

	respondJSON(w, http.StatusOK, meeting)
}

// HandleGetTranscription — получение транскрипции встречи.
func (h *Handlers) HandleGetTranscription(w http.ResponseWriter, r *http.Request) {
	meetingID := chi.URLParam(r, "id")
	userID := r.URL.Query().Get("user_id")

	if userID == "" {
		respondError(w, http.StatusBadRequest, "user_id is required")
		return
	}

	result, getErr := h.dispatcher.HandleGetFull(r.Context(), userID, meetingID)
	if getErr != nil {
		if errors.Is(getErr, domain.ErrAccessDenied) {
			respondError(w, http.StatusForbidden, getErr.Error())
			return
		}
		if errors.Is(getErr, domain.ErrNotFound) {
			respondError(w, http.StatusNotFound, getErr.Error())
			return
		}
		h.logger.Error("handle get transcription failed", zap.Error(getErr))
		respondError(w, http.StatusInternalServerError, getErr.Error())
		return
	}

	respondJSON(w, http.StatusOK, result)
}

// HandleStatus — статус обработки.
func (h *Handlers) HandleStatus(w http.ResponseWriter, r *http.Request) {
	meetingID := chi.URLParam(r, "id")
	userID := r.URL.Query().Get("user_id")

	if userID == "" {
		respondError(w, http.StatusBadRequest, "user_id is required")
		return
	}

	task, err := h.dispatcher.HandleStatus(r.Context(), userID, meetingID)
	if err != nil {
		if errors.Is(err, domain.ErrAccessDenied) {
			respondError(w, http.StatusForbidden, err.Error())
			return
		}
		if errors.Is(err, domain.ErrNotFound) {
			respondError(w, http.StatusNotFound, err.Error())
			return
		}
		h.logger.Error("handle status failed", zap.Error(err))
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}

	respondJSON(w, http.StatusOK, task)
}

// HandleSearch — поиск встреч.
func (h *Handlers) HandleSearch(w http.ResponseWriter, r *http.Request) {
	userID := r.URL.Query().Get("user_id")
	query := r.URL.Query().Get("query")

	if userID == "" {
		respondError(w, http.StatusBadRequest, "user_id is required")
		return
	}

	if query == "" {
		respondError(w, http.StatusBadRequest, "query is required")
		return
	}

	meetings, err := h.dispatcher.HandleFind(r.Context(), userID, query)
	if err != nil {
		h.logger.Error("handle search failed", zap.Error(err))
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}

	respondJSON(w, http.StatusOK, map[string]any{
		"meetings": meetings,
		"count":    len(meetings),
	})
}

// HandleChat — вопрос к LLM.
func (h *Handlers) HandleChat(w http.ResponseWriter, r *http.Request) {
	var req ChatRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	if req.UserID == "" {
		respondError(w, http.StatusBadRequest, "user_id is required")
		return
	}

	if req.Question == "" {
		respondError(w, http.StatusBadRequest, "question is required")
		return
	}

	answer, err := h.dispatcher.HandleChat(r.Context(), req.UserID, req.MeetingID, req.Question)
	if err != nil {
		if errors.Is(err, domain.ErrAccessDenied) {
			respondError(w, http.StatusForbidden, err.Error())
			return
		}
		h.logger.Error("handle chat failed", zap.Error(err))
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}

	respondJSON(w, http.StatusOK, map[string]string{
		"answer": answer,
	})
}

// HandleRetry — повторная обработка.
func (h *Handlers) HandleRetry(w http.ResponseWriter, r *http.Request) {
	meetingID := chi.URLParam(r, "id")
	userID := r.URL.Query().Get("user_id")

	if userID == "" {
		respondError(w, http.StatusBadRequest, "user_id is required")
		return
	}

	task, err := h.dispatcher.HandleRetry(r.Context(), userID, meetingID)
	if err != nil {
		if errors.Is(err, domain.ErrAccessDenied) {
			respondError(w, http.StatusForbidden, err.Error())
			return
		}
		if errors.Is(err, domain.ErrInvalidStatus) {
			respondError(w, http.StatusBadRequest, err.Error())
			return
		}
		h.logger.Error("handle retry failed", zap.Error(err))
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}

	respondJSON(w, http.StatusOK, task)
}

// HandleExport экспортирует транскрипцию встречи и возвращает файл.
func (h *Handlers) HandleExport(w http.ResponseWriter, r *http.Request) {
	meetingID := chi.URLParam(r, "id")
	userID := r.URL.Query().Get("user_id")

	if userID == "" {
		respondError(w, http.StatusBadRequest, "user_id is required")
		return
	}

	// Получаем встречу с проверкой прав
	meeting, err := h.dispatcher.HandleGet(r.Context(), userID, meetingID)
	if err != nil {
		if errors.Is(err, domain.ErrAccessDenied) {
			respondError(w, http.StatusForbidden, err.Error())
			return
		}
		if errors.Is(err, domain.ErrNotFound) {
			respondError(w, http.StatusNotFound, err.Error())
			return
		}
		h.logger.Error("failed to get meeting for export", zap.Error(err))
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}

	// Получаем транскрипцию
	transcription, tErr := h.dispatcher.GetTranscription(r.Context(), meetingID)
	if tErr != nil {
		h.logger.Error("failed to get transcription for export", zap.Error(tErr))
		respondError(w, http.StatusInternalServerError, "failed to get transcription")
		return
	}

	// Получаем выжимку (опционально)
	summary, _ := h.dispatcher.GetSummary(r.Context(), meetingID)

	// Формируем содержимое файла
	var content strings.Builder
	content.WriteString("=== ТРАНСКРИПЦИЯ ВСТРЕЧИ ===\n")
	content.WriteString(fmt.Sprintf("Meeting ID: %s\n", meeting.ID))
	content.WriteString(fmt.Sprintf("File: %s\n", meeting.FileName))
	content.WriteString(fmt.Sprintf("Date: %s\n\n", meeting.CreatedAt.Format("2006-01-02 15:04:05")))
	content.WriteString(transcription.Text)
	content.WriteString("\n\n")

	if summary != nil {
		content.WriteString("=== КРАТКАЯ ВЫЖИМКА ===\n\n")
		content.WriteString(summary.Text)
		content.WriteString("\n")
	}

	// Формируем имя файла
	fileName := fmt.Sprintf("meeting_%s.txt", meetingID[:8])

	// Устанавливаем заголовки для скачивания файла
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", fileName))
	w.Header().Set("Content-Length", fmt.Sprintf("%d", len(content.String())))

	// Отправляем файл
	if _, writeErr := w.Write([]byte(content.String())); writeErr != nil {
		h.logger.Error("failed to write file to response", zap.Error(writeErr))
		return
	}

	h.logger.Info("transcription exported",
		zap.String("meeting_id", meetingID),
		zap.String("user_id", userID),
	)
}

// HandleDelete — удаление встречи.
func (h *Handlers) HandleDelete(w http.ResponseWriter, r *http.Request) {
	meetingID := chi.URLParam(r, "id")
	userID := r.URL.Query().Get("user_id")

	if userID == "" {
		respondError(w, http.StatusBadRequest, "user_id is required")
		return
	}

	if err := h.dispatcher.HandleDelete(r.Context(), userID, meetingID); err != nil {
		if errors.Is(err, domain.ErrAccessDenied) {
			respondError(w, http.StatusForbidden, err.Error())
			return
		}
		if errors.Is(err, domain.ErrNotFound) {
			respondError(w, http.StatusNotFound, err.Error())
			return
		}
		h.logger.Error("handle delete failed", zap.Error(err))
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}

	respondJSON(w, http.StatusOK, map[string]string{
		"message": "meeting deleted successfully",
	})
}

// --- Утилиты ---

// respondJSON отправляет JSON ответ.
func respondJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(data); err != nil {
		http.Error(w, "failed to encode response", http.StatusInternalServerError)
	}
}

// respondError отправляет JSON ошибку.
func respondError(w http.ResponseWriter, status int, message string) {
	respondJSON(w, status, ErrorResponse{Error: message})
}
