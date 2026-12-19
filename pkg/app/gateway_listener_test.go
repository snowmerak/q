package app_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/snowmerak/q/v2/pkg/app"
	"github.com/snowmerak/q/v2/pkg/app/config"
	"github.com/snowmerak/q/v2/pkg/llm/decisions"
	"github.com/snowmerak/q/v2/pkg/llm/gateway"
)

func TestGatewayListener(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Values("Authorization"); len(got) != 1 || got[0] != "Bearer upstream-secret" {
			t.Errorf("unexpected upstream credentials on %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/models":
			io.WriteString(w, `{"object":"list","data":[{"id":"demo"}]}`)
		case "/v1/decisions":
			io.WriteString(w, `{"model":"demo","answers":[{"name":"red","type":"predicate","probability":0.95}],"usage":{"input_tokens":5,"output_tokens":1}}`)
		case "/v1/chat/completions":
			io.WriteString(w, `{"id":"chat1","model":"demo","choices":[{"index":0,"message":{"role":"assistant","content":"hello"},"finish_reason":"stop"}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	dir := t.TempDir()
	cfg := config.Default()
	cfg.LLM.Providers = []gateway.ProviderConfig{{
		ID: "mock", Type: "openai-compatible", Enabled: true, BaseURL: upstream.URL + "/v1",
		APIKey: "upstream-secret", ForwardHeaders: []string{"Authorization"},
	}}
	t.Setenv("TEST_JUDGE_KEY", "upstream-secret")
	cfg.Decisions = decisions.Config{
		Providers:      []decisions.ProviderConfig{{ID: "judge", Protocol: "openai", BaseURL: upstream.URL + "/v1", APIKeyEnv: "TEST_JUDGE_KEY"}},
		DefaultModelID: "judge/demo",
	}
	g := &cfg.Server.Gateway
	g.Port = reserveFreePort(t)
	g.Enabled = true
	digest := func(key string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(key))) }
	g.APIKeyHashes = []string{digest("key-one"), digest("key-two")}
	path := filepath.Join(dir, config.FileName)
	if err := config.Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	a, err := app.Open(ctx, app.Options{DataDir: dir, ListenOverride: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close(context.Background())
	addr, done, err := a.StartAsync(ctx)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Timeout: 3 * time.Second}
	request := func(method, url, key, body string, want int) string {
		t.Helper()
		req, err := http.NewRequest(method, url, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if key != "" {
			req.Header.Set("Authorization", "Bearer "+key)
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		data, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != want {
			t.Fatalf("%s %s: got %d, want %d: %s (%v)", method, url, resp.StatusCode, want, data, err)
		}
		return string(data)
	}
	main := "http://" + addr + "/api/v1"
	getConfig := request("GET", main+"/config", "", "", 200)
	if strings.Contains(getConfig, "upstream-secret") || strings.Contains(getConfig, "key-one") {
		t.Fatal("config leaked a key")
	}
	cfg, err = config.Parse([]byte(getConfig))
	if err != nil {
		t.Fatal(err)
	}
	put := func(want int) {
		t.Helper()
		raw, err := json.Marshal(cfg)
		if err != nil {
			t.Fatal(err)
		}
		request("PUT", main+"/config", "", string(raw), want)
	}
	base := "http://" + g.Address()
	models := base + "/v1/models"
	request("GET", models, "", "", 401)
	request("GET", models, "wrong", "", 401)
	request("GET", models, g.APIKeyHashes[0], "", 401)
	for _, route := range []string{"/v1/chat/completions", "/v1/responses", "/v1/embeddings", "/v1/decisions"} {
		request("POST", base+route, "", "{}", 401)
	}
	if !strings.Contains(request("GET", models, "key-one", "", 200), "mock/demo") {
		t.Fatal("missing shared model")
	}
	request("GET", models+"/mock/demo", "key-two", "", 200)
	decisionURL := base + "/v1/decisions"
	request("GET", decisionURL+"/models", "", "", 401)
	list := request("GET", decisionURL+"/models", "key-one", "", 200)
	for _, path := range []string{models, models + "/judge/demo"} {
		body := request("GET", path, "key-one", "", 200)
		if !strings.Contains(body, `"id":"judge/demo"`) || !strings.Contains(body, `"decisions":true`) {
			t.Fatalf("missing Decisions model on %s: %s", path, body)
		}
	}
	if !strings.Contains(list, "judge/demo") || strings.Contains(list, "TEST_JUDGE_KEY") || strings.Contains(list, upstream.URL) {
		t.Fatalf("unexpected Decisions catalog %s", list)
	}
	const evaluation = `{"input":"red apple","questions":[{"name":"red","type":"predicate","instructions":"Is it red?"}]}`
	if !strings.Contains(request("POST", decisionURL, "key-two", evaluation, 200), `"total_tokens":6`) {
		t.Fatal("missing decision usage")
	}
	request("GET", base+"/api/v1/config", "key-one", "", 404)
	request("GET", base+"/v1/providers/mock/chatgpt", "key-one", "", 404)
	request("POST", base+"/v1/providers/mock/chatgpt/login", "key-one", "{}", 404)
	g.APIKeyHashes = nil
	put(400)
	request("GET", models, "", "", 401)
	request("GET", models, "key-one", "", 200)
	g.NoAuth = true
	put(200)
	request("GET", models, "", "", 200)
	chat := `{"model":"mock/demo","messages":[{"role":"user","content":"hi"}]}`
	if !strings.Contains(request("POST", base+"/v1/chat/completions", "client-key", chat, 200), "hello") {
		t.Fatal("missing completion")
	}
	request("POST", decisionURL, "", evaluation, 200)
	cfg.Decisions = decisions.Config{}
	put(200)
	request("POST", decisionURL, "", evaluation, 503)
	request("GET", models+"/judge/demo", "", "", 404)
	if strings.Contains(request("GET", models, "", "", 200), "judge/demo") {
		t.Fatal("stale Decisions model after reload")
	}
	if a.CurrentConfig().LLM.Providers[0].APIKey != "upstream-secret" {
		t.Fatal("settings round trip cleared the provider key")
	}
	g.NoAuth = false
	g.APIKeyHashes = []string{digest("key-two")}
	put(200)
	request("GET", models, "key-one", "", 401)
	request("GET", models, "", "", 401)
	request("GET", models, "key-two", "", 200)
	assertStopped := func(addr string) {
		t.Helper()
		if conn, err := net.DialTimeout("tcp", addr, 250*time.Millisecond); err == nil {
			conn.Close()
			t.Fatalf("listener still running on %s", addr)
		}
	}
	old := g.Address()
	g.Port = reserveFreePort(t)
	put(200)
	assertStopped(old)
	models = "http://" + g.Address() + "/v1/models"
	request("GET", models, "key-two", "", 200)
	cfg.LLM.Providers[0].APIKey = "upstream-secret"
	cfg.LLM.Providers[0].Prefix = "changed"
	put(200)
	if !strings.Contains(request("GET", models, "key-two", "", 200), "changed/demo") {
		t.Fatal("provider reload was not applied")
	}
	g.Enabled = false
	put(200)
	assertStopped(g.Address())
	g.Enabled = true
	put(200)
	request("GET", models, "key-two", "", 200)
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("shutdown timed out")
	}
	assertStopped(g.Address())
}

func TestGatewayBindFailureStatus(t *testing.T) {
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	dir := t.TempDir()
	cfg := config.Default()
	cfg.Server.Gateway.Enabled = true
	cfg.Server.Gateway.NoAuth = true
	cfg.Server.Gateway.Port = busy.Addr().(*net.TCPAddr).Port
	if err := config.Save(filepath.Join(dir, config.FileName), cfg); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	a, err := app.Open(ctx, app.Options{DataDir: dir, ListenOverride: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close(ctx)
	if _, _, err := a.StartAsync(ctx); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	a.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/health", nil))
	var health struct {
		Gateway struct {
			Running bool
			Error   string
		}
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &health); err != nil || health.Gateway.Running || health.Gateway.Error == "" {
		t.Fatalf("incorrect bind error status: %s", rec.Body)
	}
	rec = httptest.NewRecorder()
	a.MobileHandler().ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/health", nil))
	if bytes.Contains(rec.Body.Bytes(), []byte(`"gateway"`)) {
		t.Fatal("mobile health leaked gateway state")
	}
}
