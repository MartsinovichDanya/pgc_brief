package salutespeech

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

const (
	defaultOAuthURL = "https://ngw.devices.sberbank.ru:9443/api/v2/oauth"
	defaultBaseURL  = "https://smartspeech.sber.ru/rest/v1"
	defaultScope    = "SALUTE_SPEECH_PERS"

	maxSyncAudioBytes = 2 * 1024 * 1024 // Лимит синхронного API: 2 МБ / 1 минута
	tokenRefreshSkew  = time.Minute     // Обновлять токен, если осталось меньше минуты
	asyncPollInterval = 2 * time.Second
)

var errHTTPPayloadTooLarge = errors.New("payload too large for synchronous recognition")

// Client — реализация speech.Client для SaluteSpeech REST API.
type Client struct {
	apiKey     string
	scope      string
	oauthURL   string
	baseURL    string
	httpClient *http.Client

	mu          sync.Mutex
	accessToken string
	expiresAt   time.Time
}

// NewClient создаёт новый клиент SaluteSpeech.
// apiKey — ключ авторизации (Base64 от ClientID:ClientSecret) из личного кабинета Studio.
func NewClient(apiKey, scope, baseURL, caCertPath string, timeout time.Duration) (*Client, error) {
	key := strings.TrimSpace(apiKey)
	key = strings.TrimPrefix(key, "Basic ")
	key = strings.TrimSpace(key)
	if key == "" {
		return nil, fmt.Errorf("salutespeech api key is required")
	}

	if timeout <= 0 {
		timeout = 60 * time.Second
	}

	scope = strings.TrimSpace(scope)
	if scope == "" {
		scope = defaultScope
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
		oauthURL:   defaultOAuthURL,
		baseURL:    baseURL,
		httpClient: httpCl,
	}, nil
}

// Transcribe распознаёт речь из аудиофайла.
// Для файлов <= 2 МБ сначала пробует синхронный метод, для более крупных или длинных (>=1 мин)
// автоматически использует асинхронный сценарий.
func (c *Client) Transcribe(ctx context.Context, audioPath string) (string, error) {
	info, err := os.Stat(audioPath)
	if err != nil {
		return "", fmt.Errorf("stat audio file: %w", err)
	}
	if info.IsDir() {
		return "", fmt.Errorf("audio path is a directory: %s", audioPath)
	}

	spec, err := detectAudioSpec(audioPath)
	if err != nil {
		return "", err
	}

	if info.Size() <= maxSyncAudioBytes {
		text, syncErr := c.transcribeSync(ctx, audioPath, spec)
		if syncErr == nil {
			return text, nil
		}
		if !errors.Is(syncErr, errHTTPPayloadTooLarge) {
			return "", syncErr
		}
		// Если файл < 2 МБ, но длиннее 1 минуты — переходим на асинхронный режим
	}

	return c.transcribeAsync(ctx, audioPath, spec)
}

// --- Синхронное распознавание ---

type syncRecognizeResponse struct {
	Result []string `json:"result"`
	Status int      `json:"status"`
}

func (c *Client) transcribeSync(ctx context.Context, audioPath string, spec audioSpec) (string, error) {
	respBody, statusCode, reqID, err := c.doWithAuthRetry(ctx, func(token string) (*http.Request, error) {
		f, openErr := os.Open(audioPath)
		if openErr != nil {
			return nil, fmt.Errorf("open audio file: %w", openErr)
		}

		req, reqErr := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/speech:recognize", f)
		if reqErr != nil {
			_ = f.Close()
			return nil, fmt.Errorf("create sync request: %w", reqErr)
		}

		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", spec.ContentType)
		req.Header.Set("Accept", "application/json")
		return req, nil
	})
	if err != nil {
		return "", err
	}

	if statusCode == http.StatusRequestEntityTooLarge {
		return "", errHTTPPayloadTooLarge
	}
	if statusCode >= 400 {
		return "", formatAPIError("speech:recognize", statusCode, reqID, respBody)
	}

	var parsed syncRecognizeResponse
	if unmarshalErr := json.Unmarshal(respBody, &parsed); unmarshalErr != nil {
		return "", fmt.Errorf("decode speech:recognize response: %w", unmarshalErr)
	}

	return joinUtterances(parsed.Result), nil
}

// --- Асинхронное распознавание (до 1 ГБ) ---

type uploadResponse struct {
	Status int `json:"status"`
	Result struct {
		RequestFileID string `json:"request_file_id"`
	} `json:"result"`
}

type asyncRecognizeRequest struct {
	Options       asyncRecognitionOptions `json:"options"`
	RequestFileID string                  `json:"request_file_id"`
}

type asyncRecognitionOptions struct {
	Model         string `json:"model,omitempty"`
	AudioEncoding string `json:"audio_encoding"`
	SampleRate    int    `json:"sample_rate,omitempty"`
	ChannelsCount int    `json:"channels_count,omitempty"`
	Language      string `json:"language,omitempty"`
}

type asyncTaskResponse struct {
	Status int            `json:"status"`
	Result asyncTaskState `json:"result"`
}

type asyncTaskState struct {
	ID             string `json:"id"`
	Status         string `json:"status"`
	Error          string `json:"error,omitempty"`
	ResponseFileID string `json:"response_file_id,omitempty"`
}

type asyncResultChunk struct {
	Results []struct {
		Text           string `json:"text"`
		NormalizedText string `json:"normalized_text"`
	} `json:"results"`
}

func (c *Client) transcribeAsync(ctx context.Context, audioPath string, spec audioSpec) (string, error) {
	requestFileID, err := c.uploadFile(ctx, audioPath, spec)
	if err != nil {
		return "", err
	}

	taskID, err := c.createAsyncTask(ctx, requestFileID, spec)
	if err != nil {
		return "", err
	}

	responseFileID, err := c.waitForTask(ctx, taskID)
	if err != nil {
		return "", err
	}

	return c.downloadTranscription(ctx, responseFileID)
}

func (c *Client) uploadFile(ctx context.Context, audioPath string, spec audioSpec) (string, error) {
	respBody, statusCode, reqID, err := c.doWithAuthRetry(ctx, func(token string) (*http.Request, error) {
		f, openErr := os.Open(audioPath)
		if openErr != nil {
			return nil, fmt.Errorf("open audio file for upload: %w", openErr)
		}

		req, reqErr := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/data:upload", f)
		if reqErr != nil {
			_ = f.Close()
			return nil, fmt.Errorf("create data:upload request: %w", reqErr)
		}

		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", spec.ContentType)
		req.Header.Set("Accept", "application/json")
		return req, nil
	})
	if err != nil {
		return "", err
	}

	if statusCode >= 400 {
		return "", formatAPIError("data:upload", statusCode, reqID, respBody)
	}

	var parsed uploadResponse
	if unmarshalErr := json.Unmarshal(respBody, &parsed); unmarshalErr != nil {
		return "", fmt.Errorf("decode data:upload response: %w", unmarshalErr)
	}
	if parsed.Result.RequestFileID == "" {
		return "", fmt.Errorf("data:upload returned empty request_file_id")
	}

	return parsed.Result.RequestFileID, nil
}

func (c *Client) createAsyncTask(ctx context.Context, requestFileID string, spec audioSpec) (string, error) {
	model := "general"
	if spec.SampleRate == 8000 {
		model = "callcenter"
	}

	payload := asyncRecognizeRequest{
		Options: asyncRecognitionOptions{
			Model:         model,
			AudioEncoding: spec.Encoding,
			SampleRate:    spec.SampleRate,
			ChannelsCount: spec.Channels,
			Language:      "ru-RU",
		},
		RequestFileID: requestFileID,
	}

	rawPayload, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("marshal async_recognize request: %w", err)
	}

	respBody, statusCode, reqID, err := c.doWithAuthRetry(ctx, func(token string) (*http.Request, error) {
		req, reqErr := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/speech:async_recognize", bytes.NewReader(rawPayload))
		if reqErr != nil {
			return nil, fmt.Errorf("create speech:async_recognize request: %w", reqErr)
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
		return "", formatAPIError("speech:async_recognize", statusCode, reqID, respBody)
	}

	var parsed asyncTaskResponse
	if unmarshalErr := json.Unmarshal(respBody, &parsed); unmarshalErr != nil {
		return "", fmt.Errorf("decode speech:async_recognize response: %w", unmarshalErr)
	}
	if parsed.Result.ID == "" {
		return "", fmt.Errorf("speech:async_recognize returned empty task id")
	}

	return parsed.Result.ID, nil
}

func (c *Client) waitForTask(ctx context.Context, taskID string) (string, error) {
	ticker := time.NewTicker(asyncPollInterval)
	defer ticker.Stop()

	taskURL := fmt.Sprintf("%s/task:get?id=%s", c.baseURL, url.QueryEscape(taskID))

	for {
		respBody, statusCode, reqID, err := c.doWithAuthRetry(ctx, func(token string) (*http.Request, error) {
			req, reqErr := http.NewRequestWithContext(ctx, http.MethodGet, taskURL, http.NoBody)
			if reqErr != nil {
				return nil, fmt.Errorf("create task:get request: %w", reqErr)
			}

			req.Header.Set("Authorization", "Bearer "+token)
			req.Header.Set("Accept", "application/json")
			return req, nil
		})
		if err != nil {
			return "", err
		}

		if statusCode >= 400 {
			return "", formatAPIError("task:get", statusCode, reqID, respBody)
		}

		var parsed asyncTaskResponse
		if unmarshalErr := json.Unmarshal(respBody, &parsed); unmarshalErr != nil {
			return "", fmt.Errorf("decode task:get response: %w", unmarshalErr)
		}

		switch parsed.Result.Status {
		case "DONE":
			if parsed.Result.ResponseFileID == "" {
				return "", fmt.Errorf("task %s finished with DONE but response_file_id is empty", taskID)
			}
			return parsed.Result.ResponseFileID, nil
		case "ERROR", "CANCELED":
			return "", fmt.Errorf("salutespeech task %s failed (status=%s): %s", taskID, parsed.Result.Status, parsed.Result.Error)
		}

		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-ticker.C:
		}
	}
}

func (c *Client) downloadTranscription(ctx context.Context, responseFileID string) (string, error) {
	downloadURL := fmt.Sprintf("%s/data:download?response_file_id=%s", c.baseURL, url.QueryEscape(responseFileID))

	respBody, statusCode, reqID, err := c.doWithAuthRetry(ctx, func(token string) (*http.Request, error) {
		req, reqErr := http.NewRequestWithContext(ctx, http.MethodGet, downloadURL, http.NoBody)
		if reqErr != nil {
			return nil, fmt.Errorf("create data:download request: %w", reqErr)
		}

		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Accept", "application/json")
		return req, nil
	})
	if err != nil {
		return "", err
	}

	if statusCode >= 400 {
		return "", formatAPIError("data:download", statusCode, reqID, respBody)
	}

	var chunks []asyncResultChunk
	if unmarshalErr := json.Unmarshal(respBody, &chunks); unmarshalErr != nil {
		return "", fmt.Errorf("decode data:download response: %w", unmarshalErr)
	}

	var phrases []string
	for i := range chunks {
		for j := range chunks[i].Results {
			r := chunks[i].Results[j]
			text := strings.TrimSpace(r.NormalizedText)
			if text == "" {
				text = strings.TrimSpace(r.Text)
			}
			if text != "" {
				phrases = append(phrases, text)
			}
		}
	}

	return joinUtterances(phrases), nil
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
			return nil, 0, "", fmt.Errorf("salutespeech request failed: %w", doErr)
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

	return nil, http.StatusUnauthorized, "", fmt.Errorf("salutespeech unauthorized after token refresh")
}

// --- Определение параметров аудио и TLS ---

type audioSpec struct {
	ContentType string
	Encoding    string
	SampleRate  int
	Channels    int
}

func detectAudioSpec(audioPath string) (audioSpec, error) {
	ext := strings.ToLower(filepath.Ext(audioPath))
	switch ext {
	case ".ogg", ".opus":
		return audioSpec{
			ContentType: "audio/ogg;codecs=opus",
			Encoding:    "OPUS",
			Channels:    1,
		}, nil
	case ".mp3":
		return audioSpec{
			ContentType: "audio/mpeg",
			Encoding:    "MP3",
		}, nil
	case ".flac":
		return audioSpec{
			ContentType: "audio/flac",
			Encoding:    "FLAC",
		}, nil
	case ".wav":
		rate, channels := readWAVHeader(audioPath)
		return audioSpec{
			ContentType: fmt.Sprintf("audio/x-pcm;bit=16;rate=%d", rate),
			Encoding:    "PCM_S16LE",
			SampleRate:  rate,
			Channels:    channels,
		}, nil
	case ".pcm":
		return audioSpec{
			ContentType: "audio/x-pcm;bit=16;rate=16000",
			Encoding:    "PCM_S16LE",
			SampleRate:  16000,
			Channels:    1,
		}, nil
	default:
		return audioSpec{}, fmt.Errorf("unsupported audio format %q (supported: .ogg, .opus, .mp3, .flac, .wav, .pcm)", ext)
	}
}

func readWAVHeader(path string) (sampleRate, channels int) {
	sampleRate = 16000
	channels = 1

	f, err := os.Open(path)
	if err != nil {
		return sampleRate, channels
	}
	defer func() {
		_ = f.Close()
	}()

	var header [12]byte
	if _, err := io.ReadFull(f, header[:]); err != nil {
		return sampleRate, channels
	}
	if string(header[0:4]) != "RIFF" || string(header[8:12]) != "WAVE" {
		return sampleRate, channels
	}

	for {
		var chunkHdr [8]byte
		if _, err := io.ReadFull(f, chunkHdr[:]); err != nil {
			return sampleRate, channels
		}
		chunkID := string(chunkHdr[0:4])
		chunkSize := int64(binary.LittleEndian.Uint32(chunkHdr[4:8]))

		if chunkID == "fmt " && chunkSize >= 16 {
			buf := make([]byte, 16)
			if _, err := io.ReadFull(f, buf); err != nil {
				return sampleRate, channels
			}
			ch := int(binary.LittleEndian.Uint16(buf[2:4]))
			sr := int(binary.LittleEndian.Uint32(buf[4:8]))
			if ch > 0 {
				channels = ch
			}
			if sr >= 8000 && sr <= 96000 {
				sampleRate = sr
			}
			return sampleRate, channels
		}

		// Чанки в WAV выровнены по 2 байта
		if chunkSize%2 != 0 {
			chunkSize++
		}
		if _, err := f.Seek(chunkSize, io.SeekCurrent); err != nil {
			return sampleRate, channels
		}
	}
}

func buildHTTPClient(timeout time.Duration, caCertPath string) (*http.Client, error) {
	if caCertPath == "" {
		return &http.Client{Timeout: timeout}, nil
	}

	pemBytes, err := os.ReadFile(caCertPath)
	if err != nil {
		return nil, fmt.Errorf("read salutespeech CA cert %s: %w", caCertPath, err)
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

func joinUtterances(items []string) string {
	var clean []string
	for _, s := range items {
		s = strings.TrimSpace(s)
		if s != "" {
			clean = append(clean, s)
		}
	}
	return strings.Join(clean, " ")
}

func formatAPIError(op string, statusCode int, reqID string, body []byte) error {
	msg := strings.TrimSpace(string(body))
	if reqID != "" {
		return fmt.Errorf("salutespeech %s HTTP %d (X-Request-ID=%s): %s", op, statusCode, reqID, msg)
	}
	return fmt.Errorf("salutespeech %s HTTP %d: %s", op, statusCode, msg)
}
