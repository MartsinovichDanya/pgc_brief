package http

import (
	"bytes"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/MartsinovichDanya/pgc_brief/internal/auth"
	"github.com/MartsinovichDanya/pgc_brief/internal/domain"
	"github.com/MartsinovichDanya/pgc_brief/internal/handler"
)

const (
	defaultMaxUploadSizeMB = 100
	multipartMemoryLimit   = 32 << 20 // 32 MiB в памяти, остальное во временных файлах
	defaultListLimit       = 20
	maxListLimit           = 100
)

// Handlers — HTTP хендлеры API.
type Handlers struct {
	dispatcher      *handler.Dispatcher
	logger          *zap.Logger
	tokenManager    *auth.TokenManager
	botSecret       string
	uploadsDir      string
	maxUploadSizeMB int64
}

// NewHandlers создаёт новый обработчик HTTP запросов.
func NewHandlers(
	dispatcher *handler.Dispatcher,
	logger *zap.Logger,
	tokenManager *auth.TokenManager,
	botSecret string,
	uploadsDir string,
	maxUploadSizeMB int,
) *Handlers {
	limitMB := int64(maxUploadSizeMB)
	if limitMB <= 0 {
		limitMB = defaultMaxUploadSizeMB
	}

	return &Handlers{
		dispatcher:      dispatcher,
		logger:          logger,
		tokenManager:    tokenManager,
		botSecret:       botSecret,
		uploadsDir:      uploadsDir,
		maxUploadSizeMB: limitMB,
	}
}

// --- Request/Response структуры ---

// AuthRequest — запрос на регистрацию или вход CLI-пользователя.
type AuthRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// TelegramAuthRequest — запрос от доверенного Telegram-бота на получение JWT.
type TelegramAuthRequest struct {
	ExternalID string `json:"external_id"`
}

// AuthResponse — ответ с данными пользователя и JWT токеном.
type AuthResponse struct {
	User      *domain.User `json:"user"`
	Token     string       `json:"token"`
	ExpiresAt time.Time    `json:"expires_at"`
}

// ChatRequest — запрос к чату.
type ChatRequest struct {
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
	Limit    int              `json:"limit"`
	Offset   int              `json:"offset"`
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
	Title string `json:"title"`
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
	h.respondJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// HandleRegister регистрирует нового CLI-пользователя с паролем и выдаёт JWT.
func (h *Handlers) HandleRegister(w http.ResponseWriter, r *http.Request) {
	var req AuthRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.respondError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	req.Username = strings.TrimSpace(req.Username)
	if req.Username == "" {
		h.respondError(w, http.StatusBadRequest, "username is required")
		return
	}
	if len(req.Password) < 6 {
		h.respondError(w, http.StatusBadRequest, "password must be at least 6 characters")
		return
	}

	user, err := h.dispatcher.HandleRegisterCLI(r.Context(), req.Username, req.Password)
	if err != nil {
		if errors.Is(err, domain.ErrAlreadyExists) {
			h.respondError(w, http.StatusConflict, "user already exists")
			return
		}
		h.logger.Error("handle register failed", zap.Error(err))
		h.respondError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	token, expiresAt, err := h.tokenManager.GenerateToken(user)
	if err != nil {
		h.logger.Error("failed to generate token", zap.Error(err))
		h.respondError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	h.respondJSON(w, http.StatusCreated, AuthResponse{
		User:      user,
		Token:     token,
		ExpiresAt: expiresAt,
	})
}

// HandleLogin проверяет логин/пароль CLI-пользователя и выдаёт JWT.
func (h *Handlers) HandleLogin(w http.ResponseWriter, r *http.Request) {
	var req AuthRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.respondError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	req.Username = strings.TrimSpace(req.Username)
	if req.Username == "" || req.Password == "" {
		h.respondError(w, http.StatusBadRequest, "username and password are required")
		return
	}

	user, err := h.dispatcher.HandleLoginCLI(r.Context(), req.Username, req.Password)
	if err != nil {
		if errors.Is(err, domain.ErrInvalidCredentials) {
			h.respondError(w, http.StatusUnauthorized, "invalid credentials")
			return
		}
		h.logger.Error("handle login failed", zap.Error(err))
		h.respondError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	token, expiresAt, err := h.tokenManager.GenerateToken(user)
	if err != nil {
		h.logger.Error("failed to generate token", zap.Error(err))
		h.respondError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	h.respondJSON(w, http.StatusOK, AuthResponse{
		User:      user,
		Token:     token,
		ExpiresAt: expiresAt,
	})
}

// HandleTelegramAuth аутентифицирует пользователя через доверенный Telegram-бот (по X-Bot-Secret) и выдаёт JWT.
func (h *Handlers) HandleTelegramAuth(w http.ResponseWriter, r *http.Request) {
	providedSecret := r.Header.Get("X-Bot-Secret")
	if h.botSecret == "" || subtle.ConstantTimeCompare([]byte(providedSecret), []byte(h.botSecret)) != 1 {
		h.respondError(w, http.StatusUnauthorized, "invalid bot secret")
		return
	}

	var req TelegramAuthRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.respondError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	req.ExternalID = strings.TrimSpace(req.ExternalID)
	if req.ExternalID == "" {
		h.respondError(w, http.StatusBadRequest, "external_id is required")
		return
	}

	user, err := h.dispatcher.HandleStartTelegram(r.Context(), req.ExternalID)
	if err != nil {
		h.logger.Error("handle telegram auth failed", zap.Error(err))
		h.respondError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	token, expiresAt, err := h.tokenManager.GenerateToken(user)
	if err != nil {
		h.logger.Error("failed to generate token", zap.Error(err))
		h.respondError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	h.respondJSON(w, http.StatusOK, AuthResponse{
		User:      user,
		Token:     token,
		ExpiresAt: expiresAt,
	})
}

// HandleLoad godoc
// @Summary      Загрузка файла для обработки
// @Description  Загружает аудиофайл или текстовый файл для транскрибации и анализа
// @Tags         meetings
// @Accept       multipart/form-data
// @Produce      json
// @Param        file formData file true "Аудиофайл для обработки"
// @Success      201 {object} LoadResponse "Файл загружен, задача создана"
// @Failure      400 {object} ErrorResponse "Ошибка валидации"
// @Failure      401 {object} ErrorResponse "Не авторизован"
// @Failure      413 {object} ErrorResponse "Файл слишком большой"
// @Failure      500 {object} ErrorResponse "Внутренняя ошибка"
// @Router       /meetings/load [post]
func (h *Handlers) HandleLoad(w http.ResponseWriter, r *http.Request) {
	userID, ok := h.requireUserID(w, r)
	if !ok {
		return
	}

	maxUploadBytes := h.maxUploadSizeMB << 20
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes)

	parseLimit := maxUploadBytes
	if parseLimit > multipartMemoryLimit {
		parseLimit = multipartMemoryLimit
	}

	if parseErr := r.ParseMultipartForm(parseLimit); parseErr != nil {
		var maxBytesErr *http.MaxBytesError
		if errors.As(parseErr, &maxBytesErr) {
			h.respondError(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("file exceeds max size of %d MB", h.maxUploadSizeMB))
			return
		}
		h.respondError(w, http.StatusBadRequest, "failed to parse multipart form")
		return
	}

	file, header, fileErr := r.FormFile("file")
	if fileErr != nil {
		h.respondError(w, http.StatusBadRequest, "file is required")
		return
	}
	defer file.Close()

	if mkdirErr := os.MkdirAll(h.uploadsDir, 0o755); mkdirErr != nil {
		h.logger.Error("failed to create uploads directory", zap.Error(mkdirErr))
		h.respondError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	origBase := filepath.Base(header.Filename)
	ext := filepath.Ext(origBase)
	uniqueName := uuid.New().String() + ext
	filePath := filepath.Join(h.uploadsDir, uniqueName)

	title := strings.TrimSpace(r.FormValue("title"))
	if title == "" {
		title = strings.TrimSuffix(origBase, ext)
		title = strings.ReplaceAll(title, "_", " ")
		title = strings.TrimSpace(title)
	}

	dst, createErr := os.Create(filePath)
	if createErr != nil {
		h.logger.Error("failed to create file", zap.Error(createErr))
		h.respondError(w, http.StatusInternalServerError, "failed to save file")
		return
	}

	// Компенсирующая очистка: удаляем файл при любой ошибке копирования, закрытия или сохранения в БД.
	cleanup := true
	defer func() {
		if cleanup {
			if rmErr := os.Remove(filePath); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
				h.logger.Warn("failed to remove orphaned uploaded file", zap.String("path", filePath), zap.Error(rmErr))
			}
		}
	}()

	_, copyErr := io.Copy(dst, file)
	closeErr := dst.Close()
	if copyErr != nil {
		h.logger.Error("failed to write file", zap.Error(copyErr))
		h.respondError(w, http.StatusInternalServerError, "failed to save file")
		return
	}
	if closeErr != nil {
		h.logger.Error("failed to close uploaded file", zap.Error(closeErr))
		h.respondError(w, http.StatusInternalServerError, "failed to save file")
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
		h.respondError(w, http.StatusInternalServerError, "failed to create processing task")
		return
	}

	cleanup = false

	h.respondJSON(w, http.StatusCreated, LoadResponse{
		Meeting: meeting,
		Task:    task,
	})
}

// HandleRename обновляет название встречи.
func (h *Handlers) HandleRename(w http.ResponseWriter, r *http.Request) {
	userID, ok := h.requireUserID(w, r)
	if !ok {
		return
	}

	meetingID := chi.URLParam(r, "id")
	if err := uuid.Validate(meetingID); err != nil {
		h.respondError(w, http.StatusBadRequest, "invalid meeting id")
		return
	}

	var req RenameRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.respondError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	req.Title = strings.TrimSpace(req.Title)
	if req.Title == "" {
		h.respondError(w, http.StatusBadRequest, "title is required")
		return
	}

	meeting, err := h.dispatcher.HandleRename(r.Context(), userID, meetingID, req.Title)
	if err != nil {
		if errors.Is(err, domain.ErrAccessDenied) {
			h.respondError(w, http.StatusForbidden, "access denied")
			return
		}
		if errors.Is(err, domain.ErrNotFound) {
			h.respondError(w, http.StatusNotFound, "meeting not found")
			return
		}
		h.logger.Error("handle rename failed", zap.Error(err))
		h.respondError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	h.respondJSON(w, http.StatusOK, meeting)
}

// HandleList godoc
// @Summary      Список встреч пользователя
// @Description  Возвращает список встреч пользователя с пагинацией
// @Tags         meetings
// @Produce      json
// @Param        limit query int false "Количество записей (1..100, по умолчанию 20)"
// @Param        offset query int false "Смещение (>= 0, по умолчанию 0)"
// @Success      200 {object} ListResponse "Список встреч"
// @Failure      400 {object} ErrorResponse "Некорректные параметры пагинации"
// @Failure      401 {object} ErrorResponse "Не авторизован"
// @Failure      500 {object} ErrorResponse "Внутренняя ошибка"
// @Router       /meetings [get]
func (h *Handlers) HandleList(w http.ResponseWriter, r *http.Request) {
	userID, ok := h.requireUserID(w, r)
	if !ok {
		return
	}

	limit, offset, err := parsePagination(r)
	if err != nil {
		h.respondError(w, http.StatusBadRequest, err.Error())
		return
	}

	meetings, total, listErr := h.dispatcher.HandleList(r.Context(), userID, limit, offset)
	if listErr != nil {
		h.logger.Error("handle list failed", zap.Error(listErr))
		h.respondError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	if meetings == nil {
		meetings = []domain.Meeting{}
	}

	h.respondJSON(w, http.StatusOK, ListResponse{
		Meetings: meetings,
		Total:    total,
		Limit:    limit,
		Offset:   offset,
	})
}

// HandleGet godoc
// @Summary      Получение информации о встрече
// @Description  Возвращает метаинформацию о встрече
// @Tags         meetings
// @Produce      json
// @Param        id path string true "ID встречи"
// @Success      200 {object} domain.Meeting "Информация о встрече"
// @Failure      400 {object} ErrorResponse "Некорректный ID"
// @Failure      401 {object} ErrorResponse "Не авторизован"
// @Failure      403 {object} ErrorResponse "Доступ запрещён"
// @Failure      404 {object} ErrorResponse "Встреча не найдена"
// @Router       /meetings/{id} [get]
func (h *Handlers) HandleGet(w http.ResponseWriter, r *http.Request) {
	userID, ok := h.requireUserID(w, r)
	if !ok {
		return
	}

	meetingID := chi.URLParam(r, "id")
	if err := uuid.Validate(meetingID); err != nil {
		h.respondError(w, http.StatusBadRequest, "invalid meeting id")
		return
	}

	meeting, err := h.dispatcher.HandleGet(r.Context(), userID, meetingID)
	if err != nil {
		if errors.Is(err, domain.ErrAccessDenied) {
			h.respondError(w, http.StatusForbidden, "access denied")
			return
		}
		if errors.Is(err, domain.ErrNotFound) {
			h.respondError(w, http.StatusNotFound, "meeting not found")
			return
		}
		h.logger.Error("handle get failed", zap.Error(err))
		h.respondError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	h.respondJSON(w, http.StatusOK, meeting)
}

// HandleStatus godoc
// @Summary      Получение статуса обработки встречи
// @Description  Возвращает текущий статус задачи обработки
// @Tags         meetings
// @Produce      json
// @Param        id path string true "ID встречи"
// @Success      200 {object} domain.ProcessingTask "Статус задачи"
// @Failure      400 {object} ErrorResponse "Некорректный ID"
// @Failure      401 {object} ErrorResponse "Не авторизован"
// @Failure      403 {object} ErrorResponse "Доступ запрещён"
// @Failure      404 {object} ErrorResponse "Задача не найдена"
// @Router       /meetings/{id}/status [get]
func (h *Handlers) HandleStatus(w http.ResponseWriter, r *http.Request) {
	userID, ok := h.requireUserID(w, r)
	if !ok {
		return
	}

	meetingID := chi.URLParam(r, "id")
	if err := uuid.Validate(meetingID); err != nil {
		h.respondError(w, http.StatusBadRequest, "invalid meeting id")
		return
	}

	task, err := h.dispatcher.HandleStatus(r.Context(), userID, meetingID)
	if err != nil {
		if errors.Is(err, domain.ErrAccessDenied) {
			h.respondError(w, http.StatusForbidden, "access denied")
			return
		}
		if errors.Is(err, domain.ErrNotFound) {
			h.respondError(w, http.StatusNotFound, "task not found")
			return
		}
		h.logger.Error("handle status failed", zap.Error(err))
		h.respondError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	h.respondJSON(w, http.StatusOK, task)
}

// HandleGetTranscription godoc
// @Summary      Получение транскрипции и выжимки
// @Description  Возвращает полную информацию: встречу, транскрипцию и краткую выжимку
// @Tags         meetings
// @Produce      json
// @Param        id path string true "ID встречи"
// @Success      200 {object} TranscriptionResponse "Транскрипция и выжимка"
// @Failure      400 {object} ErrorResponse "Некорректный ID"
// @Failure      401 {object} ErrorResponse "Не авторизован"
// @Failure      403 {object} ErrorResponse "Доступ запрещён"
// @Failure      404 {object} ErrorResponse "Встреча не найдена"
// @Router       /meetings/{id}/transcription [get]
func (h *Handlers) HandleGetTranscription(w http.ResponseWriter, r *http.Request) {
	userID, ok := h.requireUserID(w, r)
	if !ok {
		return
	}

	meetingID := chi.URLParam(r, "id")
	if err := uuid.Validate(meetingID); err != nil {
		h.respondError(w, http.StatusBadRequest, "invalid meeting id")
		return
	}

	result, getErr := h.dispatcher.HandleGetFull(r.Context(), userID, meetingID)
	if getErr != nil {
		if errors.Is(getErr, domain.ErrAccessDenied) {
			h.respondError(w, http.StatusForbidden, "access denied")
			return
		}
		if errors.Is(getErr, domain.ErrNotFound) {
			h.respondError(w, http.StatusNotFound, "meeting not found")
			return
		}
		h.logger.Error("handle get transcription failed", zap.Error(getErr))
		h.respondError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	h.respondJSON(w, http.StatusOK, result)
}

// HandleExport godoc
// @Summary      Экспорт транскрипции в файл
// @Description  Экспортирует транскрипцию и выжимку встречи в текстовый файл
// @Tags         meetings
// @Produce      text/plain
// @Param        id path string true "ID встречи"
// @Success      200 {file} binary "Файл с транскрипцией"
// @Failure      400 {object} ErrorResponse "Некорректный ID"
// @Failure      401 {object} ErrorResponse "Не авторизован"
// @Failure      403 {object} ErrorResponse "Доступ запрещён"
// @Failure      404 {object} ErrorResponse "Встреча или транскрипция не найдена"
// @Router       /meetings/{id}/export [get]
func (h *Handlers) HandleExport(w http.ResponseWriter, r *http.Request) {
	userID, ok := h.requireUserID(w, r)
	if !ok {
		return
	}

	meetingID := chi.URLParam(r, "id")
	if err := uuid.Validate(meetingID); err != nil {
		h.respondError(w, http.StatusBadRequest, "invalid meeting id")
		return
	}

	meeting, err := h.dispatcher.HandleGet(r.Context(), userID, meetingID)
	if err != nil {
		if errors.Is(err, domain.ErrAccessDenied) {
			h.respondError(w, http.StatusForbidden, "access denied")
			return
		}
		if errors.Is(err, domain.ErrNotFound) {
			h.respondError(w, http.StatusNotFound, "meeting not found")
			return
		}
		h.logger.Error("failed to get meeting for export", zap.Error(err))
		h.respondError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	transcription, tErr := h.dispatcher.GetTranscription(r.Context(), meetingID)
	if tErr != nil {
		if errors.Is(tErr, domain.ErrNotFound) {
			h.respondError(w, http.StatusNotFound, "transcription not found")
			return
		}
		h.logger.Error("failed to get transcription for export", zap.Error(tErr))
		h.respondError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	summary, sErr := h.dispatcher.GetSummary(r.Context(), meetingID)
	if sErr != nil && !errors.Is(sErr, domain.ErrNotFound) {
		h.logger.Error("failed to get summary for export", zap.Error(sErr))
		h.respondError(w, http.StatusInternalServerError, "internal server error")
		return
	}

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

	shortID := meetingID
	if len(shortID) > 8 {
		shortID = shortID[:8]
	}
	fileName := fmt.Sprintf("meeting_%s.txt", shortID)

	payload := []byte(content.String())
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", fileName))
	w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
	w.WriteHeader(http.StatusOK)

	if _, writeErr := w.Write(payload); writeErr != nil {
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
// @Param        query query string true "Ключевое слово для поиска"
// @Success      200 {object} SearchResponse "Результаты поиска"
// @Failure      400 {object} ErrorResponse "Параметры не указаны"
// @Failure      401 {object} ErrorResponse "Не авторизован"
// @Failure      500 {object} ErrorResponse "Внутренняя ошибка"
// @Router       /meetings/search [get]
func (h *Handlers) HandleSearch(w http.ResponseWriter, r *http.Request) {
	userID, ok := h.requireUserID(w, r)
	if !ok {
		return
	}

	query := strings.TrimSpace(r.URL.Query().Get("query"))
	if query == "" {
		h.respondError(w, http.StatusBadRequest, "query is required")
		return
	}

	meetings, err := h.dispatcher.HandleFind(r.Context(), userID, query)
	if err != nil {
		h.logger.Error("handle search failed", zap.Error(err))
		h.respondError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	if meetings == nil {
		meetings = []domain.Meeting{}
	}

	h.respondJSON(w, http.StatusOK, SearchResponse{
		Meetings: meetings,
		Count:    len(meetings),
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
// @Failure      401 {object} ErrorResponse "Не авторизован"
// @Failure      403 {object} ErrorResponse "Доступ запрещён"
// @Failure      500 {object} ErrorResponse "Внутренняя ошибка"
// @Router       /chat [post]
func (h *Handlers) HandleChat(w http.ResponseWriter, r *http.Request) {
	userID, ok := h.requireUserID(w, r)
	if !ok {
		return
	}

	var req ChatRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		h.respondError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	req.Question = strings.TrimSpace(req.Question)
	if req.Question == "" {
		h.respondError(w, http.StatusBadRequest, "question is required")
		return
	}

	if req.MeetingID != nil {
		if err := uuid.Validate(*req.MeetingID); err != nil {
			h.respondError(w, http.StatusBadRequest, "invalid meeting_id")
			return
		}
	}

	answer, err := h.dispatcher.HandleChat(r.Context(), userID, req.MeetingID, req.Question)
	if err != nil {
		if errors.Is(err, domain.ErrAccessDenied) {
			h.respondError(w, http.StatusForbidden, "access denied")
			return
		}
		h.logger.Error("handle chat failed", zap.Error(err))
		h.respondError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	h.respondJSON(w, http.StatusOK, ChatResponse{
		Answer: answer,
	})
}

// HandleRetry godoc
// @Summary      Повторная обработка встречи
// @Description  Перезапускает обработку встречи, завершившейся с ошибкой
// @Tags         meetings
// @Produce      json
// @Param        id path string true "ID встречи"
// @Success      200 {object} domain.ProcessingTask "Задача перезапущена"
// @Failure      400 {object} ErrorResponse "Нельзя повторить (статус не failed)"
// @Failure      401 {object} ErrorResponse "Не авторизован"
// @Failure      403 {object} ErrorResponse "Доступ запрещён"
// @Failure      500 {object} ErrorResponse "Внутренняя ошибка"
// @Router       /meetings/{id}/retry [post]
func (h *Handlers) HandleRetry(w http.ResponseWriter, r *http.Request) {
	userID, ok := h.requireUserID(w, r)
	if !ok {
		return
	}

	meetingID := chi.URLParam(r, "id")
	if err := uuid.Validate(meetingID); err != nil {
		h.respondError(w, http.StatusBadRequest, "invalid meeting id")
		return
	}

	task, err := h.dispatcher.HandleRetry(r.Context(), userID, meetingID)
	if err != nil {
		if errors.Is(err, domain.ErrAccessDenied) {
			h.respondError(w, http.StatusForbidden, "access denied")
			return
		}
		if errors.Is(err, domain.ErrInvalidStatus) {
			h.respondError(w, http.StatusBadRequest, "invalid status for retry")
			return
		}
		h.logger.Error("handle retry failed", zap.Error(err))
		h.respondError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	h.respondJSON(w, http.StatusOK, task)
}

// HandleDelete godoc
// @Summary      Удаление встречи
// @Description  Удаляет встречу и все связанные данные (каскадно)
// @Tags         meetings
// @Produce      json
// @Param        id path string true "ID встречи"
// @Success      200 {object} DeleteResponse "Встреча удалена"
// @Failure      400 {object} ErrorResponse "Некорректный ID"
// @Failure      401 {object} ErrorResponse "Не авторизован"
// @Failure      403 {object} ErrorResponse "Доступ запрещён"
// @Failure      404 {object} ErrorResponse "Встреча не найдена"
// @Router       /meetings/{id} [delete]
func (h *Handlers) HandleDelete(w http.ResponseWriter, r *http.Request) {
	userID, ok := h.requireUserID(w, r)
	if !ok {
		return
	}

	meetingID := chi.URLParam(r, "id")
	if err := uuid.Validate(meetingID); err != nil {
		h.respondError(w, http.StatusBadRequest, "invalid meeting id")
		return
	}

	if err := h.dispatcher.HandleDelete(r.Context(), userID, meetingID); err != nil {
		if errors.Is(err, domain.ErrAccessDenied) {
			h.respondError(w, http.StatusForbidden, "access denied")
			return
		}
		if errors.Is(err, domain.ErrNotFound) {
			h.respondError(w, http.StatusNotFound, "meeting not found")
			return
		}
		h.logger.Error("handle delete failed", zap.Error(err))
		h.respondError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	h.respondJSON(w, http.StatusOK, DeleteResponse{
		Message: "meeting deleted successfully",
	})
}

// --- Утилиты ---

func (h *Handlers) requireUserID(w http.ResponseWriter, r *http.Request) (string, bool) {
	userID, ok := UserIDFromContext(r.Context())
	if !ok {
		h.respondError(w, http.StatusUnauthorized, "unauthorized")
		return "", false
	}
	return userID, true
}

func parsePagination(r *http.Request) (limit, offset int, err error) {
	limit = defaultListLimit
	offset = 0

	if rawLimit := strings.TrimSpace(r.URL.Query().Get("limit")); rawLimit != "" {
		parsed, parseErr := strconv.Atoi(rawLimit)
		if parseErr != nil || parsed <= 0 || parsed > maxListLimit {
			return 0, 0, fmt.Errorf("limit must be an integer between 1 and %d", maxListLimit)
		}
		limit = parsed
	}

	if rawOffset := strings.TrimSpace(r.URL.Query().Get("offset")); rawOffset != "" {
		parsed, parseErr := strconv.Atoi(rawOffset)
		if parseErr != nil || parsed < 0 {
			return 0, 0, errors.New("offset must be a non-negative integer")
		}
		offset = parsed
	}

	return limit, offset, nil
}

// respondJSON сериализует данные в буфер до записи статуса, чтобы ошибка кодирования не теряла HTTP 500.
func (h *Handlers) respondJSON(w http.ResponseWriter, status int, data interface{}) {
	writeJSON(w, h.logger, status, data)
}

func (h *Handlers) respondError(w http.ResponseWriter, status int, message string) {
	h.respondJSON(w, status, ErrorResponse{Error: message})
}

func writeJSON(w http.ResponseWriter, logger *zap.Logger, status int, data interface{}) {
	var buf bytes.Buffer
	if err := json.NewEncoder(&buf).Encode(data); err != nil {
		if logger != nil {
			logger.Error("failed to encode JSON response", zap.Error(err))
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":"internal server error"}` + "\n"))
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if _, err := w.Write(buf.Bytes()); err != nil && logger != nil {
		logger.Error("failed to write HTTP response", zap.Error(err))
	}
}

func writeJSONError(w http.ResponseWriter, logger *zap.Logger, status int, message string) {
	writeJSON(w, logger, status, ErrorResponse{Error: message})
}
