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
}

// NewClient создаёт новый HTTP клиент.
func NewClient(baseURL string, timeout time.Duration) *Client {
	return &Client{
		baseURL: baseURL,
		httpClient: &http.Client{
			Timeout: timeout,
		},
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

// RenameRequest — запрос на переименование встречи.
type RenameRequest struct {
	UserID string `json:"user_id"`
	Title  string `json:"title"`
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

// --- Методы клиента ---

// Start регистрирует пользователя.
func (c *Client) Start(ctx context.Context, userID, source string) (*domain.User, error) {
	req := StartRequest{
		UserID: userID,
		Source: source,
	}

	var user domain.User
	if err := c.post(ctx, "/api/users/start", req, &user); err != nil {
		return nil, err
	}

	return &user, nil
}

// Load загружает файл для обработки.
func (c *Client) Load(ctx context.Context, userID, filePath string) (*domain.Meeting, *domain.ProcessingTask, error) {
	return c.LoadWithTitle(ctx, userID, filePath, "")
}

// LoadWithTitle загружает файл и задаёт название встречи.
func (c *Client) LoadWithTitle(ctx context.Context, userID, filePath, title string) (*domain.Meeting, *domain.ProcessingTask, error) {
	file, openErr := os.Open(filePath)
	if openErr != nil {
		return nil, nil, fmt.Errorf("failed to open file: %w", openErr)
	}
	defer file.Close()

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)

	if fieldErr := writer.WriteField("user_id", userID); fieldErr != nil {
		return nil, nil, fmt.Errorf("failed to write user_id field: %w", fieldErr)
	}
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
func (c *Client) Rename(ctx context.Context, userID, meetingID, title string) (*domain.Meeting, error) {
	req := RenameRequest{
		UserID: userID,
		Title:  title,
	}

	var meeting domain.Meeting
	path := fmt.Sprintf("/api/meetings/%s", meetingID)
	if err := c.patch(ctx, path, req, &meeting); err != nil {
		return nil, err
	}

	return &meeting, nil
}

// Export экспортирует транскрипцию и возвращает содержимое файла.
func (c *Client) Export(ctx context.Context, userID, meetingID string) (content []byte, fileName string, err error) {
	url := fmt.Sprintf("/api/meetings/%s/export?user_id=%s", meetingID, userID)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+url, http.NoBody)
	if err != nil {
		return nil, "", fmt.Errorf("failed to create request: %w", err)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		body, _ := io.ReadAll(resp.Body)
		var errResp ErrorResponse
		if jsonErr := json.Unmarshal(body, &errResp); jsonErr == nil {
			return nil, "", fmt.Errorf("HTTP %d: %s", resp.StatusCode, errResp.Error)
		}
		return nil, "", fmt.Errorf("HTTP %d: %s", resp.StatusCode, string(body))
	}

	// Получаем имя файла из заголовка
	contentDisposition := resp.Header.Get("Content-Disposition")
	fileName = "export.txt"
	if contentDisposition != "" {
		// Парсим filename="..."
		parts := strings.Split(contentDisposition, "filename=")
		if len(parts) > 1 {
			fileName = strings.Trim(parts[1], `"`)
		}
	}

	// Читаем содержимое файла
	fileContent, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, "", fmt.Errorf("failed to read file content: %w", err)
	}

	return fileContent, fileName, nil
}

// List возвращает список встреч.
func (c *Client) List(ctx context.Context, userID string) ([]domain.Meeting, int, error) {
	url := fmt.Sprintf("/api/meetings?user_id=%s", userID)

	var resp ListResponse
	if err := c.get(ctx, url, &resp); err != nil {
		return nil, 0, err
	}

	return resp.Meetings, resp.Total, nil
}

// Get возвращает информацию о встрече.
func (c *Client) Get(ctx context.Context, userID, meetingID string) (*domain.Meeting, error) {
	url := fmt.Sprintf("/api/meetings/%s?user_id=%s", meetingID, userID)

	var meeting domain.Meeting
	if err := c.get(ctx, url, &meeting); err != nil {
		return nil, err
	}

	return &meeting, nil
}

// Status возвращает статус обработки.
func (c *Client) Status(ctx context.Context, userID, meetingID string) (*domain.ProcessingTask, error) {
	url := fmt.Sprintf("/api/meetings/%s/status?user_id=%s", meetingID, userID)

	var task domain.ProcessingTask
	if err := c.get(ctx, url, &task); err != nil {
		return nil, err
	}

	return &task, nil
}

// Search выполняет поиск встреч (с корректным URL-экранированием).
func (c *Client) Search(ctx context.Context, userID, query string) ([]domain.Meeting, error) {
	path := fmt.Sprintf("/api/meetings/search?user_id=%s&query=%s",
		neturl.QueryEscape(userID),
		neturl.QueryEscape(query),
	)

	var resp SearchResponse
	if err := c.get(ctx, path, &resp); err != nil {
		return nil, err
	}

	return resp.Meetings, nil
}

// patch выполняет PATCH запрос.
func (c *Client) patch(ctx context.Context, path string, body, result any) error {
	url := c.baseURL + path

	var reqBody io.Reader
	if body != nil {
		jsonData, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("failed to marshal request: %w", err)
		}
		reqBody = bytes.NewReader(jsonData)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPatch, url, reqBody)
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()

	return c.handleResponse(resp, result)
}

// Chat задаёт вопрос LLM.
func (c *Client) Chat(ctx context.Context, userID string, meetingID *string, question string) (string, error) {
	req := ChatRequest{
		UserID:    userID,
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
func (c *Client) Retry(ctx context.Context, userID, meetingID string) (*domain.ProcessingTask, error) {
	url := fmt.Sprintf("/api/meetings/%s/retry?user_id=%s", meetingID, userID)

	var task domain.ProcessingTask
	if err := c.post(ctx, url, nil, &task); err != nil {
		return nil, err
	}

	return &task, nil
}

// Delete удаляет встречу.
func (c *Client) Delete(ctx context.Context, userID, meetingID string) error {
	url := fmt.Sprintf("/api/meetings/%s?user_id=%s", meetingID, userID)

	var resp DeleteResponse
	if err := c.delete(ctx, url, &resp); err != nil {
		return err
	}

	return nil
}

// --- Вспомогательные методы ---

// get выполняет GET запрос.
func (c *Client) get(ctx context.Context, path string, result any) error {
	url := c.baseURL + path

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, http.NoBody)
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()

	return c.handleResponse(resp, result)
}

// post выполняет POST запрос.
func (c *Client) post(ctx context.Context, path string, body, result any) error {
	url := c.baseURL + path

	var reqBody io.Reader
	if body != nil {
		jsonData, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("failed to marshal request: %w", err)
		}
		reqBody = bytes.NewReader(jsonData)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, reqBody)
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()

	return c.handleResponse(resp, result)
}

// delete выполняет DELETE запрос.
func (c *Client) delete(ctx context.Context, path string, result any) error {
	url := c.baseURL + path

	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, url, http.NoBody)
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()

	return c.handleResponse(resp, result)
}

// handleResponse обрабатывает HTTP ответ.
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

// MeetingFullResponse — полный ответ о встрече с транскрипцией и выжимкой.
type MeetingFullResponse struct {
	Meeting       *domain.Meeting       `json:"meeting"`
	Transcription *domain.Transcription `json:"transcription"`
	Summary       *domain.Summary       `json:"summary"`
}

// GetFull возвращает полную информацию о встрече: встречу + транскрипцию + выжимку.
func (c *Client) GetFull(ctx context.Context, userID, meetingID string) (*MeetingFullResponse, error) {
	url := fmt.Sprintf("/api/meetings/%s/transcription?user_id=%s", meetingID, userID)

	var resp MeetingFullResponse
	if err := c.get(ctx, url, &resp); err != nil {
		return nil, err
	}

	return &resp, nil
}
