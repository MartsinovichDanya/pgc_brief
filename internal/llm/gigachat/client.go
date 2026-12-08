package gigachat

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

const (
	defaultOAuthURL = "https://ngw.devices.sberbank.ru:9443/api/v2/oauth"
	defaultBaseURL  = "https://api.giga.chat/v1"
	defaultScope    = "GIGACHAT_API_PERS"
	defaultModel    = "GigaChat"

	tokenRefreshSkew = time.Minute
)

// Client — реализация llm.Client для GigaChat REST API.
type Client struct {
	apiKey     string
	scope      string
	model      string
	oauthURL   string
	baseURL    string
	httpClient *http.Client

	mu          sync.Mutex
	accessToken string
	expiresAt   time.Time
}

// NewClient создаёт новый клиент GigaChat.
// apiKey — Authorization Key (Base64 от ClientID:ClientSecret) из личного кабинета Studio.
func NewClient(apiKey, scope, model, baseURL, caCertPath string, timeout time.Duration) (*Client, error) {
	key := strings.TrimSpace(apiKey)
	key = strings.TrimPrefix(key, "Basic ")
	key = strings.TrimSpace(key)
	if key == "" {
		return nil, fmt.Errorf("gigachat api key is required")
	}

	if timeout <= 0 {
		timeout = 60 * time.Second
	}

	scope = strings.TrimSpace(scope)
	if scope == "" {
		scope = defaultScope
	}

	model = strings.TrimSpace(model)
	if model == "" {
		model = defaultModel
	}

	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		baseURL = defaultBaseURL
	}

	httpCl, err := buildHTTPClient(timeout, strings.TrimSpace(caCertPath))
	if err != nil {
		return nil, err
	}

	return &Client{
		apiKey:     key,
		scope:      scope,
		model:      model,
		oauthURL:   defaultOAuthURL,
		baseURL:    baseURL,
		httpClient: httpCl,
	}, nil
}

// Summarize формирует краткую структурированную выжимку текста встречи через GigaChat.
func (c *Client) Summarize(ctx context.Context, text string) (string, error) {
	if strings.TrimSpace(text) == "" {
		return "", fmt.Errorf("text to summarize is empty")
	}

	messages := []chatMessage{
		{
			Role: "system",
			Content: "Ты — ассистент для конспектирования встреч. " +
				"Составь краткую и структурированную выжимку по расшифровке встречи на русском языке: " +
				"1) Основные темы, 2) Принятые решения, 3) Задачи и договорённости. " +
				"Опирайся только на факты из текста, не выдумывай детали.",
		},
		{
			Role:    "user",
			Content: text,
		},
	}

	return c.complete(ctx, messages, 0.2)
}

// Chat отвечает на вопрос пользователя с учётом контекста встреч через GigaChat.
func (c *Client) Chat(ctx context.Context, contextText, question string) (string, error) {
	if strings.TrimSpace(question) == "" {
		return "", fmt.Errorf("question is empty")
	}

	systemPrompt := "Ты — умный помощник для работы с материалами встреч. " +
		"Отвечай точно и по делу на русском языке, опираясь на предоставленные материалы встреч. " +
		"Если ответа нет в материалах, честно скажи об этом."

	if ctxTrim := strings.TrimSpace(contextText); ctxTrim != "" {
		systemPrompt += "\n\nМатериалы встреч:\n" + ctxTrim
	}

	messages := []chatMessage{
		{
			Role:    "system",
			Content: systemPrompt,
		},
		{
			Role:    "user",
			Content: question,
		},
	}

	return c.complete(ctx, messages, 0.5)
}

// --- Chat Completions API ---

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatCompletionRequest struct {
	Model       string        `json:"model"`
	Messages    []chatMessage `json:"messages"`
	Temperature float64       `json:"temperature,omitempty"`
	Stream      bool          `json:"stream"`
}

type chatCompletionResponse struct {
	Choices []struct {
		Message      chatMessage `json:"message"`
		FinishReason string      `json:"finish_reason"`
	} `json:"choices"`
}

func (c *Client) complete(ctx context.Context, messages []chatMessage, temperature float64) (string, error) {
	payload := chatCompletionRequest{
		Model:       c.model,
		Messages:    messages,
		Temperature: temperature,
		Stream:      false,
	}

	rawPayload, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("marshal gigachat request: %w", err)
	}

	endpoint := c.baseURL + "/chat/completions"
	respBody, statusCode, reqID, err := c.doWithAuthRetry(ctx, func(token string) (*http.Request, error) {
		req, reqErr := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(rawPayload))
		if reqErr != nil {
			return nil, fmt.Errorf("create chat/completions request: %w", reqErr)
		}

		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json")
		return req, nil
	})
	if err != nil {
		return "", err
	}

	if statusCode >= 400 {
		return "", formatAPIError("chat/completions", statusCode, reqID, respBody)
	}

	var parsed chatCompletionResponse
	if unmarshalErr := json.Unmarshal(respBody, &parsed); unmarshalErr != nil {
		return "", fmt.Errorf("decode chat/completions response: %w", unmarshalErr)
	}

	if len(parsed.Choices) == 0 {
		return "", fmt.Errorf("gigachat returned empty choices")
	}

	content := strings.TrimSpace(parsed.Choices[0].Message.Content)
	if content == "" {
		return "", fmt.Errorf("gigachat returned empty message content")
	}

	return content, nil
}

// --- OAuth 2.0 авторизация и кэширование токена ---

type oauthResponse struct {
	AccessToken string `json:"access_token"`
	ExpiresAt   int64  `json:"expires_at"` // Unix timestamp в миллисекундах
}

func (c *Client) getToken(ctx context.Context) (string, error) {
	c.mu.Lock()
	if c.accessToken != "" && time.Until(c.expiresAt) > tokenRefreshSkew {
		token := c.accessToken
		c.mu.Unlock()
		return token, nil
	}
	c.mu.Unlock()

	form := url.Values{}
	form.Set("scope", c.scope)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.oauthURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", fmt.Errorf("create oauth request: %w", err)
	}

	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("RqUID", uuid.NewString())
	req.Header.Set("Authorization", "Basic "+c.apiKey)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("oauth request failed: %w", err)
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("read oauth response: %w", err)
	}

	if resp.StatusCode >= 400 {
		return "", formatAPIError("oauth", resp.StatusCode, resp.Header.Get("X-Request-ID"), body)
	}

	var parsed oauthResponse
	if unmarshalErr := json.Unmarshal(body, &parsed); unmarshalErr != nil {
		return "", fmt.Errorf("decode oauth response: %w", unmarshalErr)
	}
	if parsed.AccessToken == "" {
		return "", fmt.Errorf("oauth response returned empty access_token")
	}

	expiresAt := time.UnixMilli(parsed.ExpiresAt)
	if parsed.ExpiresAt <= 0 {
		expiresAt = time.Now().Add(29 * time.Minute)
	}

	c.mu.Lock()
	c.accessToken = parsed.AccessToken
	c.expiresAt = expiresAt
	c.mu.Unlock()

	return parsed.AccessToken, nil
}

func (c *Client) invalidateToken(failedToken string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.accessToken == failedToken {
		c.accessToken = ""
		c.expiresAt = time.Time{}
	}
}

func (c *Client) doWithAuthRetry(
	ctx context.Context,
	buildReq func(token string) (*http.Request, error),
) (body []byte, statusCode int, requestID string, err error) {
	for attempt := 0; attempt < 2; attempt++ {
		token, tokenErr := c.getToken(ctx)
		if tokenErr != nil {
			return nil, 0, "", tokenErr
		}

		req, reqErr := buildReq(token)
		if reqErr != nil {
			return nil, 0, "", reqErr
		}

		resp, doErr := c.httpClient.Do(req)
		if doErr != nil {
			return nil, 0, "", fmt.Errorf("gigachat request failed: %w", doErr)
		}

		respBody, readErr := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if readErr != nil {
			return nil, resp.StatusCode, resp.Header.Get("X-Request-ID"), fmt.Errorf("read response body: %w", readErr)
		}

		if resp.StatusCode == http.StatusUnauthorized && attempt == 0 {
			c.invalidateToken(token)
			continue
		}

		return respBody, resp.StatusCode, resp.Header.Get("X-Request-ID"), nil
	}

	return nil, http.StatusUnauthorized, "", fmt.Errorf("gigachat unauthorized after token refresh")
}

func buildHTTPClient(timeout time.Duration, caCertPath string) (*http.Client, error) {
	if caCertPath == "" {
		return &http.Client{Timeout: timeout}, nil
	}

	pemBytes, err := os.ReadFile(caCertPath)
	if err != nil {
		return nil, fmt.Errorf("read gigachat CA cert %s: %w", caCertPath, err)
	}

	pool, err := x509.SystemCertPool()
	if err != nil || pool == nil {
		pool = x509.NewCertPool()
	}
	if !pool.AppendCertsFromPEM(pemBytes) {
		return nil, fmt.Errorf("failed to parse PEM CA cert from %s", caCertPath)
	}

	transport := &http.Transport{
		TLSClientConfig: &tls.Config{
			RootCAs:    pool,
			MinVersion: tls.VersionTLS12,
		},
	}

	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
	}, nil
}

func formatAPIError(op string, statusCode int, reqID string, body []byte) error {
	msg := strings.TrimSpace(string(body))
	if reqID != "" {
		return fmt.Errorf("gigachat %s HTTP %d (X-Request-ID=%s): %s", op, statusCode, reqID, msg)
	}
	return fmt.Errorf("gigachat %s HTTP %d: %s", op, statusCode, msg)
}
