//go:build !windows

package app_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/snowmerak/q/v2/internal/providerenv"
	"github.com/snowmerak/q/v2/pkg/app"
	"github.com/snowmerak/q/v2/pkg/app/config"
	"github.com/snowmerak/q/v2/pkg/llm/decisions"
	"github.com/snowmerak/q/v2/pkg/llm/gateway"
)

func TestProviderEnvironmentReload(t *testing.T) {
	prevEnv := providerenv.Replace(nil)
	t.Cleanup(func() { providerenv.Replace(prevEnv) })

	var mu sync.Mutex
	var llmAuths []string
	var decAuths []string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/models":
			mu.Lock()
			llmAuths = append(llmAuths, r.Header.Get("Authorization"))
			mu.Unlock()
			_, _ = io.WriteString(w, `{"object":"list","data":[{"id":"demo"}]}`)
		case "/v1/decisions":
			mu.Lock()
			decAuths = append(decAuths, r.Header.Get("Authorization"))
			mu.Unlock()
			_, _ = io.WriteString(w, `{"model":"demo","answers":[{"name":"ok","type":"predicate","probability":0.9}],"usage":{"input_tokens":1,"output_tokens":1}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()

	dir := t.TempDir()
	keyFile := filepath.Join(dir, "key.txt")
	if err := os.WriteFile(keyFile, []byte("rotated-secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TEST_RELOAD_LLM_KEY", "initial-secret")
	t.Setenv("TEST_RELOAD_DEC_KEY", "initial-secret")

	cfg := config.Default()
	cfg.LLM.Providers = []gateway.ProviderConfig{{
		ID: "mock", Type: "openai-compatible", Enabled: true,
		BaseURL: upstream.URL + "/v1", APIKeyEnv: "TEST_RELOAD_LLM_KEY",
	}}
	cfg.Decisions = decisions.Config{
		Providers:      []decisions.ProviderConfig{{ID: "judge", Protocol: "openai", BaseURL: upstream.URL + "/v1", APIKeyEnv: "TEST_RELOAD_DEC_KEY"}},
		DefaultModelID: "judge/demo",
	}
	cfg.Server.Gateway.Port = reserveFreePort(t)
	cfg.Server.Gateway.Enabled = true
	cfg.Server.Gateway.NoAuth = true

	cfgPath := filepath.Join(dir, config.FileName)
	if err := config.Save(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a, err := app.Open(ctx, app.Options{DataDir: dir, ListenOverride: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close(context.Background())
	addr, _, err := a.StartAsync(ctx)
	if err != nil {
		t.Fatal(err)
	}

	client := &http.Client{Timeout: 5 * time.Second}
	reloadURL := "http://" + addr + "/api/v1/settings/provider-environment/reload"
	doReload := func() (int, string) {
		t.Helper()
		req, err := http.NewRequest(http.MethodPost, reloadURL, nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(body)
	}
	putConfig := func(next config.Config) {
		t.Helper()
		raw, err := json.Marshal(next)
		if err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequest(http.MethodPut, "http://"+addr+"/api/v1/config", strings.NewReader(string(raw)))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			body, _ := io.ReadAll(resp.Body)
			t.Fatalf("PUT /config = %d: %s", resp.StatusCode, body)
		}
	}

	// Unconfigured command returns 409 on non-Windows.
	if runtime.GOOS != "windows" {
		status, _ := doReload()
		if status != http.StatusConflict {
			t.Fatalf("unconfigured reload status = %d, want 409", status)
		}
	}

	// Configure a failing command that leaks a secret on stderr/stdout.
	cfg.ProviderEnvironment = config.ProviderEnvironmentConfig{
		Shell:   "/bin/sh",
		Command: `echo leak-me >&2; exit 2`,
	}
	putConfig(cfg)
	status, body := doReload()
	if status != http.StatusUnprocessableEntity {
		t.Fatalf("failing command status = %d, want 422: %s", status, body)
	}
	if strings.Contains(body, "leak-me") {
		t.Fatalf("error body leaked command output: %s", body)
	}

	// Configure a command returning rotated credentials from keyFile.
	cfg.ProviderEnvironment = config.ProviderEnvironmentConfig{
		Shell:   "/bin/sh",
		Command: `key="$(cat '` + keyFile + `')"; printf '{"TEST_RELOAD_LLM_KEY":"%s","TEST_RELOAD_DEC_KEY":"%s","UNUSED":"x"}' "$key" "$key"`,
	}
	putConfig(cfg)

	status, body = doReload()
	if status != http.StatusOK {
		t.Fatalf("reload status = %d, want 200: %s", status, body)
	}
	if strings.Contains(body, "rotated-secret") {
		t.Fatalf("response leaked credential value: %s", body)
	}
	var result providerenv.Result
	if err := json.Unmarshal([]byte(body), &result); err != nil {
		t.Fatal(err)
	}
	wantLoaded := []string{"TEST_RELOAD_DEC_KEY", "TEST_RELOAD_LLM_KEY"}
	if result.Source != providerenv.SourceCommand || !slices.Equal(result.Loaded, wantLoaded) || len(result.Missing) != 0 {
		t.Fatalf("result = %+v", result)
	}
	if got := os.Getenv("TEST_RELOAD_LLM_KEY"); got != "initial-secret" {
		t.Fatalf("process env was mutated: %q", got)
	}

	// Verify the gateway uses the rotated credential for both LLM and Decisions.
	mu.Lock()
	llmAuths = nil
	decAuths = nil
	mu.Unlock()
	resp, err := client.Post("http://"+addr+"/api/v1/models/refresh", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("models refresh status = %d", resp.StatusCode)
	}
	decResp, err := client.Post(
		"http://"+cfg.Server.Gateway.Address()+"/v1/decisions",
		"application/json",
		strings.NewReader(`{"model":"judge/demo","input":"hi","questions":[{"name":"ok","type":"predicate","instructions":"ok?"}]}`),
	)
	if err != nil {
		t.Fatal(err)
	}
	decBody, _ := io.ReadAll(decResp.Body)
	_ = decResp.Body.Close()
	if decResp.StatusCode != http.StatusOK {
		t.Fatalf("decisions status = %d: %s", decResp.StatusCode, decBody)
	}
	mu.Lock()
	gotLLM := slices.Clone(llmAuths)
	gotDec := slices.Clone(decAuths)
	mu.Unlock()
	if !slices.Contains(gotLLM, "Bearer rotated-secret") {
		t.Fatalf("LLM upstream auth headers = %v, want rotated-secret", gotLLM)
	}
	if !slices.Contains(gotDec, "Bearer rotated-secret") {
		t.Fatalf("Decisions upstream auth headers = %v, want rotated-secret", gotDec)
	}

	// Empty refreshed keys cause provider rebuild failure, rolling back to rotated-secret.
	if err := os.WriteFile(keyFile, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	status, body = doReload()
	if status != http.StatusBadGateway {
		t.Fatalf("empty key reload status = %d, want 502: %s", status, body)
	}
	if got := providerenv.Getenv("TEST_RELOAD_LLM_KEY"); got != "rotated-secret" {
		t.Fatalf("expected rollback to rotated-secret, got %q", got)
	}
}
