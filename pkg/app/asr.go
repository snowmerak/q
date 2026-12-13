package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/snowmerak/q/v2/pkg/app/config"
	"github.com/snowmerak/q/v2/pkg/llm/gateway"
	"github.com/snowmerak/q/v2/pkg/task"
)

type httpTranscriber struct {
	endpoint string
	apiKey   string
	headers  map[string]string
	model    string
	language string
	prompt   string
	timeout  time.Duration
	client   *http.Client
}

var errASRInvalidInput = errors.New("invalid asr configuration")

func parseASRBaseURL(rawBaseURL string) (*url.URL, error) {
	trimmed := strings.TrimRight(strings.TrimSpace(rawBaseURL), "/")
	if trimmed == "" {
		return nil, fmt.Errorf("%w: app: asr base_url is required", errASRInvalidInput)
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return nil, fmt.Errorf("%w: app: invalid asr base_url %q: %v", errASRInvalidInput, rawBaseURL, err)
	}
	scheme := strings.ToLower(u.Scheme)
	if (scheme != "http" && scheme != "https") || strings.TrimSpace(u.Host) == "" {
		return nil, fmt.Errorf("%w: app: asr base_url %q must include http(s) scheme and host", errASRInvalidInput, rawBaseURL)
	}
	return u, nil
}

func resolveTranscriptionsURL(rawBaseURL string) (string, error) {
	u, err := parseASRBaseURL(rawBaseURL)
	if err != nil {
		return "", err
	}
	cleanPath := strings.TrimRight(u.Path, "/")
	switch {
	case strings.HasSuffix(cleanPath, "/audio/transcriptions"):
		u.Path = cleanPath
	case cleanPath == "":
		u.Path = "/v1/audio/transcriptions"
	default:
		u.Path = cleanPath + "/audio/transcriptions"
	}
	return u.String(), nil
}

func resolveASRModelsURL(rawBaseURL string) (string, error) {
	u, err := parseASRBaseURL(rawBaseURL)
	if err != nil {
		return "", err
	}
	cleanPath := strings.TrimRight(u.Path, "/")
	cleanPath = strings.TrimSuffix(cleanPath, "/audio/transcriptions")
	cleanPath = strings.TrimRight(cleanPath, "/")
	switch {
	case cleanPath == "":
		u.Path = "/v1/models"
	case strings.HasSuffix(cleanPath, "/models"):
		u.Path = cleanPath
	default:
		u.Path = cleanPath + "/models"
	}
	return u.String(), nil
}

func resolveASRCredentials(
	cfg config.ASRConfig,
	providers []gateway.ProviderConfig,
	lookupEnv func(string) string,
) (baseURL, apiKey string, headers map[string]string, err error) {
	if lookupEnv == nil {
		lookupEnv = os.Getenv
	}

	var apiKeyEnv string
	if pid := strings.TrimSpace(cfg.ProviderID); pid != "" {
		var found *gateway.ProviderConfig
		for i := range providers {
			if strings.TrimSpace(providers[i].ID) == pid {
				found = &providers[i]
				break
			}
		}
		if found == nil {
			return "", "", nil, fmt.Errorf("%w: app: asr provider %q not found", errASRInvalidInput, pid)
		}
		if !found.Enabled {
			return "", "", nil, fmt.Errorf("%w: app: asr provider %q is disabled", errASRInvalidInput, pid)
		}
		baseURL = strings.TrimSpace(found.BaseURL)
		if baseURL == "" {
			switch found.Type {
			case "openrouter":
				baseURL = "https://openrouter.ai/api/v1"
			case "grok", "xai":
				baseURL = "https://api.x.ai/v1"
			}
		}
		apiKeyEnv = strings.TrimSpace(found.APIKeyEnv)
		apiKey = strings.TrimSpace(found.APIKey)
		if len(found.Headers) > 0 {
			headers = maps.Clone(found.Headers)
		}
	} else {
		baseURL = strings.TrimSpace(cfg.BaseURL)
		apiKeyEnv = strings.TrimSpace(cfg.APIKeyEnv)
	}

	if apiKey == "" && apiKeyEnv != "" {
		apiKey = strings.TrimSpace(lookupEnv(apiKeyEnv))
		if apiKey == "" {
			return "", "", nil, fmt.Errorf("%w: app: asr environment variable %s is empty", errASRInvalidInput, apiKeyEnv)
		}
	}
	return baseURL, apiKey, headers, nil
}

func newHTTPTranscriber(
	cfg config.ASRConfig,
	providers []gateway.ProviderConfig,
	lookupEnv func(string) string,
) (*httpTranscriber, error) {
	model := strings.TrimSpace(cfg.Model)
	if model == "" {
		return nil, errors.New("app: asr model is required")
	}

	baseURL, apiKey, headers, err := resolveASRCredentials(cfg, providers, lookupEnv)
	if err != nil {
		return nil, err
	}

	endpoint, err := resolveTranscriptionsURL(baseURL)
	if err != nil {
		return nil, err
	}

	timeout := time.Duration(cfg.TimeoutMS) * time.Millisecond
	if timeout <= 0 {
		timeout = 240 * time.Second
	}

	return &httpTranscriber{
		endpoint: endpoint,
		apiKey:   apiKey,
		headers:  headers,
		model:    model,
		language: strings.TrimSpace(cfg.Language),
		prompt:   strings.TrimSpace(cfg.Prompt),
		timeout:  timeout,
		client: &http.Client{
			Timeout: timeout,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}, nil
}

func (t *httpTranscriber) Transcribe(ctx context.Context, req task.TranscribeRequest) (task.TranscribeResult, error) {
	if t == nil {
		return task.TranscribeResult{}, errors.New("app: nil asr transcriber")
	}
	if len(req.Audio) == 0 {
		return task.TranscribeResult{}, errors.New("app: audio payload is empty")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	var cancel context.CancelFunc
	if t.timeout > 0 {
		ctx, cancel = context.WithTimeout(ctx, t.timeout)
		defer cancel()
	}

	filename := strings.TrimSpace(req.Filename)
	if filename == "" {
		filename = "speech.wav"
	}
	language := strings.TrimSpace(req.Language)
	if language == "" {
		language = t.language
	}
	prompt := strings.TrimSpace(req.Prompt)
	if prompt == "" {
		prompt = t.prompt
	}

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	if err := mw.WriteField("model", t.model); err != nil {
		return task.TranscribeResult{}, err
	}
	if err := mw.WriteField("response_format", "json"); err != nil {
		return task.TranscribeResult{}, err
	}
	if language != "" {
		if err := mw.WriteField("language", language); err != nil {
			return task.TranscribeResult{}, err
		}
	}
	if prompt != "" {
		if err := mw.WriteField("prompt", prompt); err != nil {
			return task.TranscribeResult{}, err
		}
	}
	part, err := mw.CreateFormFile("file", filename)
	if err != nil {
		return task.TranscribeResult{}, err
	}
	if _, err := part.Write(req.Audio); err != nil {
		return task.TranscribeResult{}, err
	}
	if err := mw.Close(); err != nil {
		return task.TranscribeResult{}, err
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, t.endpoint, &body)
	if err != nil {
		return task.TranscribeResult{}, err
	}
	httpReq.Header.Set("Content-Type", mw.FormDataContentType())
	httpReq.Header.Set("Accept", "application/json")
	for k, v := range t.headers {
		if strings.TrimSpace(k) != "" {
			httpReq.Header.Set(k, v)
		}
	}
	if t.apiKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+t.apiKey)
	}

	resp, err := t.client.Do(httpReq)
	if err != nil {
		return task.TranscribeResult{}, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return task.TranscribeResult{}, fmt.Errorf("asr upstream returned redirect HTTP %d", resp.StatusCode)
	}

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return task.TranscribeResult{}, fmt.Errorf("read asr response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet := strings.TrimSpace(string(respBytes))
		if len(snippet) > 512 {
			snippet = snippet[:512] + "…"
		}
		if snippet == "" {
			snippet = http.StatusText(resp.StatusCode)
		}
		return task.TranscribeResult{}, fmt.Errorf("asr HTTP %d: %s", resp.StatusCode, snippet)
	}

	trimmed := strings.TrimSpace(string(respBytes))
	contentType := strings.ToLower(resp.Header.Get("Content-Type"))
	if strings.HasPrefix(contentType, "text/plain") {
		return task.TranscribeResult{
			Text:     trimmed,
			Language: language,
			Model:    t.model,
		}, nil
	}

	var decoded struct {
		Text     string  `json:"text"`
		Language string  `json:"language"`
		Duration float64 `json:"duration"`
	}
	if err := json.Unmarshal(respBytes, &decoded); err != nil {
		if trimmed != "" && !strings.HasPrefix(trimmed, "{") && !strings.HasPrefix(trimmed, "[") {
			return task.TranscribeResult{
				Text:     trimmed,
				Language: language,
				Model:    t.model,
			}, nil
		}
		return task.TranscribeResult{}, fmt.Errorf("decode asr response: %w", err)
	}
	if decoded.Language == "" {
		decoded.Language = language
	}
	return task.TranscribeResult{
		Text:     strings.TrimSpace(decoded.Text),
		Language: decoded.Language,
		Duration: decoded.Duration,
		Model:    t.model,
	}, nil
}

// ASRModelInfo describes a model advertised by an ASR-compatible /v1/models endpoint.
type ASRModelInfo struct {
	ID      string `json:"id"`
	OwnedBy string `json:"owned_by,omitempty"`
}

func fetchASRModels(
	ctx context.Context,
	cfg config.ASRConfig,
	providers []gateway.ProviderConfig,
	lookupEnv func(string) string,
) ([]ASRModelInfo, error) {
	baseURL, apiKey, headers, err := resolveASRCredentials(cfg, providers, lookupEnv)
	if err != nil {
		return nil, err
	}
	endpoint, err := resolveASRModelsURL(baseURL)
	if err != nil {
		return nil, err
	}

	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("%w: build asr models request: %v", errASRInvalidInput, err)
	}
	httpReq.Header.Set("Accept", "application/json")
	for k, v := range headers {
		if strings.TrimSpace(k) != "" {
			httpReq.Header.Set(k, v)
		}
	}
	if apiKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+apiKey)
	}

	client := &http.Client{
		Timeout: 15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := client.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return nil, fmt.Errorf("asr models upstream returned redirect HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, fmt.Errorf("read asr models response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet := strings.TrimSpace(string(body))
		if len(snippet) > 512 {
			snippet = snippet[:512] + "…"
		}
		if snippet == "" {
			snippet = http.StatusText(resp.StatusCode)
		}
		return nil, fmt.Errorf("asr models HTTP %d: %s", resp.StatusCode, snippet)
	}

	var envelope struct {
		Data   []ASRModelInfo `json:"data"`
		Models []ASRModelInfo `json:"models"`
	}
	var rawList []ASRModelInfo
	if err := json.Unmarshal(body, &envelope); err == nil {
		switch {
		case len(envelope.Data) > 0:
			rawList = envelope.Data
		case len(envelope.Models) > 0:
			rawList = envelope.Models
		}
	} else {
		if errArr := json.Unmarshal(body, &rawList); errArr != nil {
			return nil, fmt.Errorf("decode asr models response: %w", err)
		}
	}

	seen := make(map[string]struct{}, len(rawList))
	out := make([]ASRModelInfo, 0, len(rawList))
	for _, item := range rawList {
		id := strings.TrimSpace(item.ID)
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, ASRModelInfo{
			ID:      id,
			OwnedBy: strings.TrimSpace(item.OwnedBy),
		})
	}
	return out, nil
}
