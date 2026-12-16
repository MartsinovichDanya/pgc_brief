package http

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	neturl "net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/MartsinovichDanya/pgc_brief/internal/domain"
)

// Client — HTTP клиент для взаимодействия с API сервером.
type Client struct {
	baseURL    string
	httpClient *http.Client
	token      string
	botSecret  string
}

// NewClient создаёт новый HTTP клиент.
func NewClient(baseURL string, timeout time.Duration) *Client {
	return &Client{
		baseURL: strings.TrimRight(baseURL, "/"),
		httpClient: &http.Client{
			Timeout: timeout,
		},
	}
}

// WithToken возвращает копию клиента с установленным Bearer JWT токеном (потокобезопасно переиспользует httpClient).
func (c *Client) WithToken(token string) *Client {
	clone := *c
	clone.token = token
	return &clone
}

// WithBotSecret возвращает копию клиента с установленным секретом Telegram-бота.
func (c *Client) WithBotSecret(secret string) *Client {
	clone := *c
	clone.botSecret = secret
	return &clone
}

// --- Request/Response структуры ---

// AuthRequest — запрос на регистрацию или вход CLI-пользователя.
type AuthRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// TelegramAuthRequest — запрос от Telegram-бота на получение токена пользователя.
type TelegramAuthRequest struct {
	ExternalID string `json:"external_id"`
}

// AuthResponse — ответ аутентификации с пользователем и JWT.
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

// RenameRequest — запрос на переименование встречи.
type RenameRequest struct {
	Title string `json:"title"`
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

// MeetingFullResponse — полный ответ о встрече с транскрипцией и выжимкой.
type MeetingFullResponse struct {
	Meeting       *domain.Meeting       `json:"meeting"`
	Transcription *domain.Transcription `json:"transcription"`
	Summary       *domain.Summary       `json:"summary"`
}

// --- Методы аутентификации ---

// Register регистрирует нового CLI-пользователя и возвращает JWT.
func (c *Client) Register(ctx context.Context, username, password string) (*AuthResponse, error) {
	var resp AuthResponse
	if err := c.doJSON(ctx, http.MethodPost, "/api/auth/register", AuthRequest{
		Username: username,
		Password: password,
	}, nil, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// Login аутентифицирует CLI-пользователя и возвращает JWT.
func (c *Client) Login(ctx context.Context, username, password string) (*AuthResponse, error) {
	var resp AuthResponse
	if err := c.doJSON(ctx, http.MethodPost, "/api/auth/login", AuthRequest{
		Username: username,
		Password: password,
	}, nil, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// AuthTelegram запрашивает JWT для Telegram-пользователя от имени доверенного бота.
func (c *Client) AuthTelegram(ctx context.Context, externalID string) (*AuthResponse, error) {
	headers := map[string]string{
		"X-Bot-Secret": c.botSecret,
	}
	var resp AuthResponse
	if err := c.doJSON(ctx, http.MethodPost, "/api/auth/telegram", TelegramAuthRequest{
		ExternalID: externalID,
	}, headers, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// --- Методы клиента ---

// Load загружает файл для обработки.
func (c *Client) Load(ctx context.Context, filePath string) (*domain.Meeting, *domain.ProcessingTask, error) {
	return c.LoadWithTitle(ctx, filePath, "")
}

// LoadWithTitle загружает файл и задаёт название встречи.
func (c *Client) LoadWithTitle(ctx context.Context, filePath, title string) (*domain.Meeting, *domain.ProcessingTask, error) {
	file, openErr := os.Open(filePath)
	if openErr != nil {
		return nil, nil, fmt.Errorf("failed to open file: %w", openErr)
	}
	defer file.Close()

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)

	if strings.TrimSpace(title) != "" {
		if fieldErr := writer.WriteField("title", strings.TrimSpace(title)); fieldErr != nil {
			return nil, nil, fmt.Errorf("failed to write title field: %w", fieldErr)
		}
	}

	part, partErr := writer.CreateFormFile("file", filepath.Base(filePath))
	if partErr != nil {
		return nil, nil, fmt.Errorf("failed to create form file: %w", partErr)
	}

	if _, copyErr := io.Copy(part, file); copyErr != nil {
		return nil, nil, fmt.Errorf("failed to copy file content: %w", copyErr)
	}

	if closeErr := writer.Close(); closeErr != nil {
		return nil, nil, fmt.Errorf("failed to close multipart writer: %w", closeErr)
	}

	url := c.baseURL + "/api/meetings/load"
	req, reqErr := http.NewRequestWithContext(ctx, http.MethodPost, url, &body)
	if reqErr != nil {
		return nil, nil, fmt.Errorf("failed to create request: %w", reqErr)
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	c.applyAuth(req)

	resp, doErr := c.httpClient.Do(req)
	if doErr != nil {
		return nil, nil, fmt.Errorf("failed to send request: %w", doErr)
	}
	defer resp.Body.Close()

	var loadResp LoadResponse
	if handleErr := c.handleResponse(resp, &loadResp); handleErr != nil {
		return nil, nil, handleErr
	}

	return loadResp.Meeting, loadResp.Task, nil
}

// Rename переименовывает встречу.
func (c *Client) Rename(ctx context.Context, meetingID, title string) (*domain.Meeting, error) {
	var meeting domain.Meeting
	path := fmt.Sprintf("/api/meetings/%s", meetingID)
	if err := c.patch(ctx, path, RenameRequest{Title: title}, &meeting); err != nil {
		return nil, err
	}
	return &meeting, nil
}

// Export экспортирует транскрипцию и возвращает содержимое файла.
func (c *Client) Export(ctx context.Context, meetingID string) (content []byte, fileName string, err error) {
	url := fmt.Sprintf("/api/meetings/%s/export", meetingID)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+url, http.NoBody)
	if err != nil {
		return nil, "", fmt.Errorf("failed to create request: %w", err)
	}
	c.applyAuth(req)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		body, _ := io.ReadAll(resp.Body)
		var errResp ErrorResponse
		if jsonErr := json.Unmarshal(body, &errResp); jsonErr == nil && errResp.Error != "" {
			return nil, "", fmt.Errorf("HTTP %d: %s", resp.StatusCode, errResp.Error)
		}
		return nil, "", fmt.Errorf("HTTP %d: %s", resp.StatusCode, string(body))
	}

	contentDisposition := resp.Header.Get("Content-Disposition")
	fileName = "export.txt"
	if contentDisposition != "" {
		parts := strings.Split(contentDisposition, "filename=")
		if len(parts) > 1 {
			fileName = strings.Trim(parts[1], `"`)
		}
	}

	fileContent, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, "", fmt.Errorf("failed to read file content: %w", err)
	}

	return fileContent, fileName, nil
}

// List возвращает список встреч с пагинацией.
func (c *Client) List(ctx context.Context, limit, offset int) ([]domain.Meeting, int, error) {
	path := fmt.Sprintf("/api/meetings?limit=%d&offset=%d", limit, offset)

	var resp ListResponse
	if err := c.get(ctx, path, &resp); err != nil {
		return nil, 0, err
	}

	return resp.Meetings, resp.Total, nil
}

// Get возвращает информацию о встрече.
func (c *Client) Get(ctx context.Context, meetingID string) (*domain.Meeting, error) {
	path := fmt.Sprintf("/api/meetings/%s", meetingID)

	var meeting domain.Meeting
	if err := c.get(ctx, path, &meeting); err != nil {
		return nil, err
	}

	return &meeting, nil
}

// Status возвращает статус обработки.
func (c *Client) Status(ctx context.Context, meetingID string) (*domain.ProcessingTask, error) {
	path := fmt.Sprintf("/api/meetings/%s/status", meetingID)

	var task domain.ProcessingTask
	if err := c.get(ctx, path, &task); err != nil {
		return nil, err
	}

	return &task, nil
}

// GetFull возвращает полную информацию о встрече: встречу + транскрипцию + выжимку.
func (c *Client) GetFull(ctx context.Context, meetingID string) (*MeetingFullResponse, error) {
	path := fmt.Sprintf("/api/meetings/%s/transcription", meetingID)

	var resp MeetingFullResponse
	if err := c.get(ctx, path, &resp); err != nil {
		return nil, err
	}

	return &resp, nil
}

// Search выполняет поиск встреч.
func (c *Client) Search(ctx context.Context, query string) ([]domain.Meeting, error) {
	path := fmt.Sprintf("/api/meetings/search?query=%s", neturl.QueryEscape(query))

	var resp SearchResponse
	if err := c.get(ctx, path, &resp); err != nil {
		return nil, err
	}

	return resp.Meetings, nil
}

// Chat задаёт вопрос LLM.
func (c *Client) Chat(ctx context.Context, meetingID *string, question string) (string, error) {
	req := ChatRequest{
		MeetingID: meetingID,
		Question:  question,
	}

	var resp ChatResponse
	if err := c.post(ctx, "/api/chat", req, &resp); err != nil {
		return "", err
	}

	return resp.Answer, nil
}

// Retry перезапускает обработку встречи.
func (c *Client) Retry(ctx context.Context, meetingID string) (*domain.ProcessingTask, error) {
	path := fmt.Sprintf("/api/meetings/%s/retry", meetingID)

	var task domain.ProcessingTask
	if err := c.post(ctx, path, nil, &task); err != nil {
		return nil, err
	}

	return &task, nil
}

// Delete удаляет встречу.
func (c *Client) Delete(ctx context.Context, meetingID string) error {
	path := fmt.Sprintf("/api/meetings/%s", meetingID)

	var resp DeleteResponse
	return c.delete(ctx, path, &resp)
}

// --- Вспомогательные методы ---

func (c *Client) applyAuth(req *http.Request) {
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
}

func (c *Client) get(ctx context.Context, path string, result any) error {
	return c.doJSON(ctx, http.MethodGet, path, nil, nil, result)
}

func (c *Client) post(ctx context.Context, path string, body, result any) error {
	return c.doJSON(ctx, http.MethodPost, path, body, nil, result)
}

func (c *Client) patch(ctx context.Context, path string, body, result any) error {
	return c.doJSON(ctx, http.MethodPatch, path, body, nil, result)
}

func (c *Client) delete(ctx context.Context, path string, result any) error {
	return c.doJSON(ctx, http.MethodDelete, path, nil, nil, result)
}

func (c *Client) doJSON(ctx context.Context, method, path string, body any, extraHeaders map[string]string, result any) error {
	url := c.baseURL + path

	var reqBody io.Reader = http.NoBody
	if body != nil {
		jsonData, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("failed to marshal request: %w", err)
		}
		reqBody = bytes.NewReader(jsonData)
	}

	req, err := http.NewRequestWithContext(ctx, method, url, reqBody)
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	c.applyAuth(req)
	for k, v := range extraHeaders {
		req.Header.Set(k, v)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()

	return c.handleResponse(resp, result)
}

func (c *Client) handleResponse(resp *http.Response, result any) error {
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("failed to read response: %w", err)
	}

	if resp.StatusCode >= 400 {
		var errResp ErrorResponse
		if err := json.Unmarshal(body, &errResp); err != nil {
			return fmt.Errorf("HTTP %d: %s", resp.StatusCode, string(body))
		}
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, errResp.Error)
	}

	if result != nil {
		if err := json.Unmarshal(body, result); err != nil {
			return fmt.Errorf("failed to unmarshal response: %w", err)
		}
	}

	return nil
}
