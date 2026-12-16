package local

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Client — реализация speech.Client для работы с whisper.cpp HTTP-сервером.
type Client struct {
	baseURL    string
	httpClient *http.Client
}

type inferenceResponse struct {
	Text  string `json:"text"`
	Error string `json:"error,omitempty"`
}

// NewClient создаёт новый клиент для whisper.cpp сервера.
func NewClient(baseURL string, timeout time.Duration) (*Client, error) {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		return nil, fmt.Errorf("base_url is required for local whisper.cpp server")
	}

	if timeout <= 0 {
		timeout = 5 * time.Minute
	}

	return &Client{
		baseURL: baseURL,
		httpClient: &http.Client{
			Timeout: timeout,
		},
	}, nil
}

// Transcribe отправляет аудиофайл на whisper.cpp сервер и возвращает распознанный текст.
func (c *Client) Transcribe(ctx context.Context, audioPath string) (string, error) {
	info, err := os.Stat(audioPath)
	if err != nil {
		return "", fmt.Errorf("stat audio file: %w", err)
	}
	if info.IsDir() {
		return "", fmt.Errorf("audio path is a directory: %s", audioPath)
	}

	pr, pw := io.Pipe()
	writer := multipart.NewWriter(pw)
	errCh := make(chan error, 1)

	go func() {
		defer func() {
			_ = pw.Close()
		}()

		f, openErr := os.Open(audioPath)
		if openErr != nil {
			_ = pw.CloseWithError(fmt.Errorf("open audio file: %w", openErr))
			errCh <- openErr
			return
		}
		defer func() {
			_ = f.Close()
		}()

		part, partErr := writer.CreateFormFile("file", filepath.Base(audioPath))
		if partErr != nil {
			_ = pw.CloseWithError(fmt.Errorf("create form file: %w", partErr))
			errCh <- partErr
			return
		}

		if _, copyErr := io.Copy(part, f); copyErr != nil {
			_ = pw.CloseWithError(fmt.Errorf("copy audio file: %w", copyErr))
			errCh <- copyErr
			return
		}

		if fieldErr := writer.WriteField("response_format", "json"); fieldErr != nil {
			_ = pw.CloseWithError(fmt.Errorf("write response_format field: %w", fieldErr))
			errCh <- fieldErr
			return
		}

		if closeErr := writer.Close(); closeErr != nil {
			_ = pw.CloseWithError(fmt.Errorf("close multipart writer: %w", closeErr))
			errCh <- closeErr
			return
		}

		errCh <- nil
	}()

	endpoint := c.baseURL + "/inference"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, pr)
	if err != nil {
		_ = pr.Close()
		<-errCh
		return "", fmt.Errorf("create inference request: %w", err)
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		_ = pr.Close()
		<-errCh
		return "", fmt.Errorf("whisper.cpp server request failed: %w", err)
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	if resp.StatusCode >= 400 {
		_ = pr.Close()
	}

	body, readErr := io.ReadAll(resp.Body)
	if writeErr := <-errCh; writeErr != nil && resp.StatusCode < 400 {
		return "", writeErr
	}
	if readErr != nil {
		return "", fmt.Errorf("read whisper.cpp response: %w", readErr)
	}

	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("whisper.cpp server HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var parsed inferenceResponse
	if unmarshalErr := json.Unmarshal(body, &parsed); unmarshalErr != nil {
		return "", fmt.Errorf("decode whisper.cpp response: %w", unmarshalErr)
	}
	if parsed.Error != "" {
		return "", fmt.Errorf("whisper.cpp server error: %s", parsed.Error)
	}

	return strings.TrimSpace(parsed.Text), nil
}
