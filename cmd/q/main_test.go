package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/snowmerak/q/v2/pkg/app/config"
	"github.com/snowmerak/q/v2/pkg/llm/gateway"
)

func TestRunCDPHelpDoesNotStartServer(t *testing.T) {
	if code := run(context.Background(), []string{"cdp", "help"}); code != 0 {
		t.Fatalf("expected exit code 0 for q cdp help, got %d", code)
	}
}

func TestGatewayStart(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"object":"list","data":[{"id":"test"}]}`)
	}))
	defer upstream.Close()
	dir := t.TempDir()
	cfg := config.Default()
	cfg.LLM.Providers = []gateway.ProviderConfig{{
		ID: "local", Type: "openai-compatible", Enabled: true, BaseURL: upstream.URL + "/v1",
	}}
	path := filepath.Join(dir, config.FileName)
	if err := config.Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	t.Setenv("Q_TEST_GATEWAY_KEY", "client-key")
	args := []string{"gateway", "start", "--data-dir", dir}
	for _, opts := range [][]string{nil, {"--no-auth", "--api-key-env", "Q_TEST_GATEWAY_KEY"}} {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		code := run(ctx, append(args, opts...))
		cancel()
		if code != 1 {
			t.Fatalf("expected invalid auth to fail, got %d", code)
		}
	}
	for _, auth := range []bool{false, true} {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		addr := ln.Addr().String()
		cmd := append(args, "--host", "127.0.0.1", "--port", strconv.Itoa(ln.Addr().(*net.TCPAddr).Port))
		ln.Close()
		if auth {
			cmd = append(cmd, "--api-key-env", "Q_TEST_GATEWAY_KEY")
		} else {
			cmd = append(cmd, "--no_auth")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		done := make(chan int, 1)
		go func() { done <- run(ctx, cmd) }()
		client := &http.Client{Timeout: time.Second}
		check := func(key string, want int, model string) {
			t.Helper()
			for {
				req, _ := http.NewRequest("GET", "http://"+addr+"/v1/models", nil)
				if key != "" {
					req.Header.Set("Authorization", "Bearer "+key)
				}
				resp, err := client.Do(req)
				if err == nil {
					body, _ := io.ReadAll(resp.Body)
					resp.Body.Close()
					if resp.StatusCode == want && strings.Contains(string(body), model) {
						return
					}
				}
				select {
				case code := <-done:
					t.Fatalf("gateway exited early: %d", code)
				case <-ctx.Done():
					t.Fatalf("gateway did not return %d with %q", want, model)
				case <-time.After(30 * time.Millisecond):
				}
			}
		}
		if auth {
			check("", 401, "invalid_api_key")
			check("client-key", 200, "local/test")
			cfg.LLM.Providers[0].Prefix = "new"
			if err := config.Save(path, cfg); err != nil {
				cancel()
				t.Fatal(err)
			}
			check("client-key", 200, "new/test")
		} else {
			check("", 200, "local/test")
		}
		cancel()
		select {
		case code := <-done:
			if code != 0 {
				t.Fatalf("gateway exited: %d", code)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("gateway shutdown timeout")
		}
	}
}
