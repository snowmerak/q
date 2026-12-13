package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/snowmerak/q/v2/pkg/app"
	"github.com/snowmerak/q/v2/pkg/app/config"
)

func TestASREndpointAndMobileAccess(t *testing.T) {
	var (
		gotAuth           string
		gotModel          string
		gotResponseFormat string
		gotLanguage       string
		gotFilename       string
		gotAudio          []byte
	)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/audio/transcriptions" {
			http.Error(w, "unexpected path: "+r.URL.Path, http.StatusNotFound)
			return
		}
		gotAuth = r.Header.Get("Authorization")
		if err := r.ParseMultipartForm(4 << 20); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		gotModel = r.FormValue("model")
		gotResponseFormat = r.FormValue("response_format")
		gotLanguage = r.FormValue("language")
		f, fh, err := r.FormFile("file")
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		defer func() { _ = f.Close() }()
		gotFilename = fh.Filename
		gotAudio, _ = io.ReadAll(f)

		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"text":"안녕하세요 Q 모바일 음성 명령"}`)
	}))
	defer upstream.Close()

	t.Setenv("TEST_ASR_API_KEY", "test-tiiny-key")

	ctx := context.Background()
	a, err := app.Open(ctx, app.Options{DataDir: t.TempDir(), ListenOverride: "127.0.0.1:0"})
	if err != nil {
		t.Fatalf("app.Open: %v", err)
	}
	defer func() { _ = a.Close(ctx) }()

	mainH := a.Handler()
	mobileH := a.MobileHandler()

	// Disabled by default -> 503.
	rec := postMultipartAudio(t, mainH, "/api/v1/audio/transcriptions", "speech.wav", []byte("RIFFfake"), "")
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when ASR disabled, got %d body=%s", rec.Code, rec.Body.String())
	}

	// Enable ASR via PUT /api/v1/config (hot reload).
	cfg := config.Default()
	cfg.ASR = config.ASRConfig{
		Enabled:       true,
		BaseURL:       upstream.URL + "/v1",
		APIKeyEnv:     "TEST_ASR_API_KEY",
		Model:         "Qwen/Qwen3-ASR-1.7B",
		Language:      "ko",
		TimeoutMS:     30000,
		VoiceSendMode: "auto",
		VADMode:       "silero",
		SilenceMS:     1800,
	}
	cfgBytes, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	putRec := httptest.NewRecorder()
	mainH.ServeHTTP(putRec, httptest.NewRequest(http.MethodPut, "/api/v1/config", bytes.NewReader(cfgBytes)))
	if putRec.Code != http.StatusOK {
		t.Fatalf("PUT /api/v1/config failed: %d body=%s", putRec.Code, putRec.Body.String())
	}

	// Mobile health advertises ASR enabled without leaking base_url or api_key_env.
	mHealthRec := httptest.NewRecorder()
	mobileH.ServeHTTP(mHealthRec, httptest.NewRequest(http.MethodGet, "/api/v1/health", nil))
	if mHealthRec.Code != http.StatusOK {
		t.Fatalf("mobile health status=%d", mHealthRec.Code)
	}
	if bytes.Contains(mHealthRec.Body.Bytes(), []byte("TEST_ASR_API_KEY")) || bytes.Contains(mHealthRec.Body.Bytes(), []byte(upstream.URL)) {
		t.Fatalf("mobile health leaked ASR config details: %s", mHealthRec.Body.String())
	}
	var healthPayload struct {
		ASR struct {
			Enabled       bool   `json:"enabled"`
			VoiceSendMode string `json:"voice_send_mode"`
			VADMode       string `json:"vad_mode"`
			SilenceMS     int    `json:"silence_ms"`
		} `json:"asr"`
	}
	if err := json.Unmarshal(mHealthRec.Body.Bytes(), &healthPayload); err != nil {
		t.Fatalf("decode mobile health: %v", err)
	}
	if !healthPayload.ASR.Enabled ||
		healthPayload.ASR.VoiceSendMode != "auto" ||
		healthPayload.ASR.VADMode != "silero" ||
		healthPayload.ASR.SilenceMS != 1800 {
		t.Fatalf("unexpected mobile health ASR state: %+v", healthPayload.ASR)
	}

	// Mobile handler proxies audio transcription to upstream OpenAI-compatible ASR server.
	mRec := postMultipartAudio(t, mobileH, "/api/v1/audio/transcriptions", "voice.wav", []byte("RIFFwavdata"), "")
	if mRec.Code != http.StatusOK {
		t.Fatalf("mobile transcription failed: %d body=%s", mRec.Code, mRec.Body.String())
	}
	var trResp struct {
		Text  string `json:"text"`
		Model string `json:"model"`
	}
	if err := json.Unmarshal(mRec.Body.Bytes(), &trResp); err != nil {
		t.Fatalf("decode transcription response: %v", err)
	}
	if trResp.Text != "안녕하세요 Q 모바일 음성 명령" || trResp.Model != "Qwen/Qwen3-ASR-1.7B" {
		t.Fatalf("unexpected transcription response: %+v", trResp)
	}
	if gotAuth != "Bearer test-tiiny-key" ||
		gotModel != "Qwen/Qwen3-ASR-1.7B" ||
		gotResponseFormat != "json" ||
		gotLanguage != "ko" ||
		gotFilename != "voice.wav" ||
		string(gotAudio) != "RIFFwavdata" {
		t.Fatalf("upstream received unexpected multipart request: auth=%q model=%q fmt=%q lang=%q file=%q audio=%q",
			gotAuth, gotModel, gotResponseFormat, gotLanguage, gotFilename, string(gotAudio))
	}
}

func postMultipartAudio(t *testing.T, handler http.Handler, path, filename string, audio []byte, language string) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, err := mw.CreateFormFile("file", filename)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(audio); err != nil {
		t.Fatal(err)
	}
	if language != "" {
		if err := mw.WriteField("language", language); err != nil {
			t.Fatal(err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, path, &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func TestASRModelsDiscoveryEndpoint(t *testing.T) {
	var gotAuth string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.Error(w, "unexpected path: "+r.URL.Path, http.StatusNotFound)
			return
		}
		gotAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"object":"list","data":[{"id":"Qwen/Qwen3-ASR-1.7B","owned_by":"qwen"},{"id":"openai/whisper-large-v3","owned_by":"openai"}]}`)
	}))
	defer upstream.Close()

	t.Setenv("TEST_ASR_MODELS_KEY", "test-models-key")

	ctx := context.Background()
	a, err := app.Open(ctx, app.Options{DataDir: t.TempDir(), ListenOverride: "127.0.0.1:0"})
	if err != nil {
		t.Fatalf("app.Open: %v", err)
	}
	defer func() { _ = a.Close(ctx) }()

	mainH := a.Handler()

	// Standalone custom endpoint discovery (even when /audio/transcriptions suffix is supplied).
	payload, _ := json.Marshal(map[string]string{
		"base_url":    upstream.URL + "/v1/audio/transcriptions",
		"api_key_env": "TEST_ASR_MODELS_KEY",
	})
	rec := httptest.NewRecorder()
	mainH.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/audio/models", bytes.NewReader(payload)))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/v1/audio/models failed: %d body=%s", rec.Code, rec.Body.String())
	}
	if gotAuth != "Bearer test-models-key" {
		t.Fatalf("expected auth header Bearer test-models-key, got %q", gotAuth)
	}

	var decoded struct {
		Models []app.ASRModelInfo `json:"models"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &decoded); err != nil {
		t.Fatalf("decode models response: %v", err)
	}
	if len(decoded.Models) != 2 || decoded.Models[0].ID != "Qwen/Qwen3-ASR-1.7B" || decoded.Models[1].ID != "openai/whisper-large-v3" {
		t.Fatalf("unexpected discovered models: %+v", decoded.Models)
	}

	// Missing base URL and provider returns 400 invalid_input.
	badRec := httptest.NewRecorder()
	mainH.ServeHTTP(badRec, httptest.NewRequest(http.MethodPost, "/api/v1/audio/models", bytes.NewReader([]byte(`{}`))))
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on missing base_url, got %d body=%s", badRec.Code, badRec.Body.String())
	}
}
