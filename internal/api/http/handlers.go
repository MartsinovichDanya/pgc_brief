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

// ChatRequest — запрос к чату.
type ChatRequest struct {
	UserID    string  `json:"user_id"`
	MeetingID *string `json:"meeting_id"`
	Question  string  `json:"question"`
}

// ErrorResponse — структура ошибки.
type ErrorResponse struct {
	Error string `json:"error"`
}

// LoadResponse — ответ на загрузку файла.
type LoadResponse struct {
	Meeting *domain.Meeting        `json:"meeting"`
	Task    *domain.ProcessingTask `json:"task"`
}

// ListResponse — ответ на список встреч.
type ListResponse struct {
	Meetings []domain.Meeting `json:"meetings"`
	Total    int              `json:"total"`
}

// SearchResponse — ответ на поиск.
type SearchResponse struct {
	Meetings []domain.Meeting `json:"meetings"`
	Count    int              `json:"count"`
}

// ChatResponse — ответ на вопрос к LLM.
type ChatResponse struct {
	Answer string `json:"answer"`
}

// DeleteResponse — ответ на удаление.
type DeleteResponse struct {
	Message string `json:"message"`
}

// RenameRequest — запрос на переименование встречи.
type RenameRequest struct {
	UserID string `json:"user_id"`
	Title  string `json:"title"`
}

// TranscriptionResponse — ответ с транскрипцией.
type TranscriptionResponse struct {
	Meeting       *domain.Meeting       `json:"meeting"`
	Transcription *domain.Transcription `json:"transcription"`
	Summary       *domain.Summary       `json:"summary"`
}

// --- Хендлеры ---

// HandleHealth godoc
// @Summary      Проверка работоспособности
// @Description  Возвращает статус "ok" если сервер работает
// @Tags         system
// @Produce      json
// @Success      200 {object} map[string]string "status: ok"
// @Router       /health [get]
//
//nolint:revive // r parameter is required by http.Handler interface
func (h *Handlers) HandleHealth(w http.ResponseWriter, r *http.Request) {
	respondJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// HandleStart godoc
// @Summary      Регистрация пользователя
// @Description  Регистрирует нового пользователя или возвращает существующего
// @Tags         users
// @Accept       json
// @Produce      json
// @Param        request body StartRequest true "Данные пользователя"
// @Success      200 {object} domain.User "Пользователь зарегистрирован"
// @Failure      400 {object} ErrorResponse "Ошибка валидации"
// @Failure      500 {object} ErrorResponse "Внутренняя ошибка"
// @Router       /users/start [post]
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

// HandleLoad godoc
// @Summary      Загрузка файла для обработки
// @Description  Загружает аудиофайл или текстовый файл для транскрибации и анализа
// @Tags         meetings
// @Accept       multipart/form-data
// @Produce      json
// @Param        user_id formData string true "ID пользователя"
// @Param        file formData file true "Аудиофайл для обработки"
// @Success      201 {object} LoadResponse "Файл загружен, задача создана"
// @Failure      400 {object} ErrorResponse "Ошибка валидации"
// @Failure      500 {object} ErrorResponse "Внутренняя ошибка"
// @Router       /meetings/load [post]
func (h *Handlers) HandleLoad(w http.ResponseWriter, r *http.Request) {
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

	if mkdirErr := os.MkdirAll(h.uploadsDir, 0o755); mkdirErr != nil {
		h.logger.Error("failed to create uploads directory", zap.Error(mkdirErr))
		respondError(w, http.StatusInternalServerError, "failed to create uploads directory")
		return
	}

	ext := filepath.Ext(header.Filename)
	uniqueName := uuid.New().String() + ext
	filePath := filepath.Join(h.uploadsDir, uniqueName)
	title := strings.TrimSpace(r.FormValue("title"))
	if title == "" {
		origBase := filepath.Base(header.Filename)
		title = strings.TrimSuffix(origBase, filepath.Ext(origBase))
		title = strings.ReplaceAll(title, "_", " ")
		title = strings.TrimSpace(title)
	}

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

	meeting, task, loadErr := h.dispatcher.HandleLoadWithTitle(r.Context(), userID, filePath, title)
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

// HandleRename обновляет название встречи.
func (h *Handlers) HandleRename(w http.ResponseWriter, r *http.Request) {
	meetingID := chi.URLParam(r, "id")

	var req RenameRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	if req.UserID == "" {
		req.UserID = r.URL.Query().Get("user_id")
	}
	if req.UserID == "" {
		respondError(w, http.StatusBadRequest, "user_id is required")
		return
	}

	req.Title = strings.TrimSpace(req.Title)
	if req.Title == "" {
		respondError(w, http.StatusBadRequest, "title is required")
		return
	}

	meeting, err := h.dispatcher.HandleRename(r.Context(), req.UserID, meetingID, req.Title)
	if err != nil {
		if errors.Is(err, domain.ErrAccessDenied) {
			respondError(w, http.StatusForbidden, err.Error())
			return
		}
		if errors.Is(err, domain.ErrNotFound) {
			respondError(w, http.StatusNotFound, err.Error())
			return
		}
		h.logger.Error("handle rename failed", zap.Error(err))
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}

	respondJSON(w, http.StatusOK, meeting)
}

// HandleList godoc
// @Summary      Список встреч пользователя
// @Description  Возвращает список всех встреч пользователя с пагинацией
// @Tags         meetings
// @Produce      json
// @Param        user_id query string true "ID пользователя"
// @Success      200 {object} ListResponse "Список встреч"
// @Failure      400 {object} ErrorResponse "user_id не указан"
// @Failure      500 {object} ErrorResponse "Внутренняя ошибка"
// @Router       /meetings [get]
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

	respondJSON(w, http.StatusOK, map[string]interface{}{
		"meetings": meetings,
		"total":    total,
	})
}

// HandleGet godoc
// @Summary      Получение информации о встрече
// @Description  Возвращает метаинформацию о встрече
// @Tags         meetings
// @Produce      json
// @Param        id path string true "ID встречи"
// @Param        user_id query string true "ID пользователя"
// @Success      200 {object} domain.Meeting "Информация о встрече"
// @Failure      400 {object} ErrorResponse "user_id не указан"
// @Failure      403 {object} ErrorResponse "Доступ запрещён"
// @Failure      404 {object} ErrorResponse "Встреча не найдена"
// @Router       /meetings/{id} [get]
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

// HandleStatus godoc
// @Summary      Получение статуса обработки встречи
// @Description  Возвращает текущий статус задачи обработки
// @Tags         meetings
// @Produce      json
// @Param        id path string true "ID встречи"
// @Param        user_id query string true "ID пользователя"
// @Success      200 {object} domain.ProcessingTask "Статус задачи"
// @Failure      400 {object} ErrorResponse "user_id не указан"
// @Failure      403 {object} ErrorResponse "Доступ запрещён"
// @Failure      404 {object} ErrorResponse "Задача не найдена"
// @Router       /meetings/{id}/status [get]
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

// HandleGetTranscription godoc
// @Summary      Получение транскрипции и выжимки
// @Description  Возвращает полную информацию: встречу, транскрипцию и краткую выжимку
// @Tags         meetings
// @Produce      json
// @Param        id path string true "ID встречи"
// @Param        user_id query string true "ID пользователя"
// @Success      200 {object} TranscriptionResponse "Транскрипция и выжимка"
// @Failure      400 {object} ErrorResponse "user_id не указан"
// @Failure      403 {object} ErrorResponse "Доступ запрещён"
// @Failure      404 {object} ErrorResponse "Встреча не найдена"
// @Router       /meetings/{id}/transcription [get]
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

// HandleExport godoc
// @Summary      Экспорт транскрипции в файл
// @Description  Экспортирует транскрипцию и выжимку встречи в текстовый файл
// @Tags         meetings
// @Produce      text/plain
// @Param        id path string true "ID встречи"
// @Param        user_id query string true "ID пользователя"
// @Success      200 {file} binary "Файл с транскрипцией"
// @Failure      400 {object} ErrorResponse "user_id не указан"
// @Failure      403 {object} ErrorResponse "Доступ запрещён"
// @Failure      404 {object} ErrorResponse "Встреча не найдена"
// @Router       /meetings/{id}/export [get]
func (h *Handlers) HandleExport(w http.ResponseWriter, r *http.Request) {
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
		h.logger.Error("failed to get meeting for export", zap.Error(err))
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}

	transcription, tErr := h.dispatcher.GetTranscription(r.Context(), meetingID)
	if tErr != nil {
		h.logger.Error("failed to get transcription for export", zap.Error(tErr))
		respondError(w, http.StatusInternalServerError, "failed to get transcription")
		return
	}

	summary, _ := h.dispatcher.GetSummary(r.Context(), meetingID)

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

	fileName := fmt.Sprintf("meeting_%s.txt", meetingID[:8])

	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", fileName))
	w.Header().Set("Content-Length", fmt.Sprintf("%d", len(content.String())))

	if _, writeErr := w.Write([]byte(content.String())); writeErr != nil {
		h.logger.Error("failed to write file to response", zap.Error(writeErr))
		return
	}

	h.logger.Info("transcription exported",
		zap.String("meeting_id", meetingID),
		zap.String("user_id", userID),
	)
}

// HandleSearch godoc
// @Summary      Поиск встреч по ключевому слову
// @Description  Выполняет полнотекстовый поиск по транскрипциям и выжимкам
// @Tags         meetings
// @Produce      json
// @Param        user_id query string true "ID пользователя"
// @Param        query query string true "Ключевое слово для поиска"
// @Success      200 {object} SearchResponse "Результаты поиска"
// @Failure      400 {object} ErrorResponse "Параметры не указаны"
// @Failure      500 {object} ErrorResponse "Внутренняя ошибка"
// @Router       /meetings/search [get]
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

	respondJSON(w, http.StatusOK, map[string]interface{}{
		"meetings": meetings,
		"count":    len(meetings),
	})
}

// HandleChat godoc
// @Summary      Вопрос к LLM
// @Description  Задаёт вопрос LLM по материалам встреч (конкретной или всех)
// @Tags         chat
// @Accept       json
// @Produce      json
// @Param        request body ChatRequest true "Вопрос и контекст"
// @Success      200 {object} ChatResponse "Ответ от LLM"
// @Failure      400 {object} ErrorResponse "Ошибка валидации"
// @Failure      403 {object} ErrorResponse "Доступ запрещён"
// @Failure      500 {object} ErrorResponse "Внутренняя ошибка"
// @Router       /chat [post]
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

// HandleRetry godoc
// @Summary      Повторная обработка встречи
// @Description  Перезапускает обработку встречи, завершившейся с ошибкой
// @Tags         meetings
// @Produce      json
// @Param        id path string true "ID встречи"
// @Param        user_id query string true "ID пользователя"
// @Success      200 {object} domain.ProcessingTask "Задача перезапущена"
// @Failure      400 {object} ErrorResponse "Нельзя повторить (статус не failed)"
// @Failure      403 {object} ErrorResponse "Доступ запрещён"
// @Failure      500 {object} ErrorResponse "Внутренняя ошибка"
// @Router       /meetings/{id}/retry [post]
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

// HandleDelete godoc
// @Summary      Удаление встречи
// @Description  Удаляет встречу и все связанные данные (каскадно)
// @Tags         meetings
// @Produce      json
// @Param        id path string true "ID встречи"
// @Param        user_id query string true "ID пользователя"
// @Success      200 {object} DeleteResponse "Встреча удалена"
// @Failure      400 {object} ErrorResponse "user_id не указан"
// @Failure      403 {object} ErrorResponse "Доступ запрещён"
// @Failure      404 {object} ErrorResponse "Встреча не найдена"
// @Router       /meetings/{id} [delete]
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
func respondJSON(w http.ResponseWriter, status int, data interface{}) {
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
