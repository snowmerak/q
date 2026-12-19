package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/snowmerak/q/v2/pkg/app/config"
	"github.com/snowmerak/q/v2/pkg/task"
)

func TestMCPLocalAPI(t *testing.T) {
	a := &App{mcp: task.NewMCPManagerForDataDir(t.TempDir())}
	defer a.mcp.Close()
	a.mcp.Configure(t.Context(), []config.MCPServerConfig{{ID: "test", Transport: "http", URL: "https://example.com/mcp"}})
	main, mobile := a.Handler(), a.MobileHandler()
	const root = "/api/v1/mcp/servers"
	const origin = "http://127.0.0.1:17070"
	for _, tc := range []struct {
		handler                    http.Handler
		action, peer, site, header string
		want                       int
	}{
		{main, "", "127.0.0.1", origin, "", 200},
		{mobile, "", "127.0.0.1", origin, "", 404},
		{mobile, "/test/login", "127.0.0.1", origin, "1", 404},
		{main, "", "192.0.2.8", "", "", 403},
		{main, "/test/credentials", "127.0.0.1", "https://example.com", "1", 403},
		{main, "/test/login", "127.0.0.1", origin, "", 403},
		{main, "/test/credentials", "127.0.0.1", origin, "1", 409},
	} {
		method := "GET"
		if tc.action != "" {
			method = "POST"
		}
		r := httptest.NewRequest(method, origin+root+tc.action, strings.NewReader(`{"server":{"id":"test","url":"https://changed.example/mcp"},"values":{"token":"never-echo"}}`))
		r.RemoteAddr = tc.peer + ":50000"
		r.Header.Set("Origin", tc.site)
		r.Header.Set("X-Q-MCP", tc.header)
		w := httptest.NewRecorder()
		tc.handler.ServeHTTP(w, r)
		if w.Code != tc.want || strings.Contains(w.Body.String(), "never-echo") {
			t.Errorf("%s %s: got %d want %d", tc.action, tc.site, w.Code, tc.want)
		}
		if tc.want == 200 && (!strings.Contains(w.Body.String(), "disabled") || w.Header().Get("Cache-Control") != "no-store") {
			t.Error("bad status response")
		}
	}
}

func TestMCPConfigRoundTrip(t *testing.T) {
	ctx := t.Context()
	a, err := Open(ctx, Options{DataDir: t.TempDir(), ListenOverride: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close(ctx)
	h := a.Handler()
	request := func(method, path, body string) string {
		t.Helper()
		req := httptest.NewRequest(method, "http://127.0.0.1:17070/api/v1/"+path, strings.NewReader(body))
		req.RemoteAddr = "127.0.0.1:49000"
		req.Header.Set("X-Q-MCP", "1")
		req.Header.Set("Origin", "http://127.0.0.1:17070")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != 200 || strings.Contains(rec.Body.String(), "secret-marker") {
			t.Fatalf("unsafe or failed %s %s, code %d", method, path, rec.Code)
		}
		return rec.Body.String()
	}
	cfg := config.Default()
	cfg.Tools.MCPServers = []config.MCPServerConfig{
		{ID: "local", Transport: "stdio", Command: "test", Env: map[string]string{"KEY": "secret-marker"}},
		{ID: "remote", Transport: "http", URL: "https://example.invalid/mcp", Auth: &config.MCPAuth{Type: "bearer", Source: "keyring"}},
	}
	data, _ := json.Marshal(cfg)
	remote := httptest.NewRequest("PUT", "http://127.0.0.1:17070/api/v1/config", strings.NewReader(string(data)))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, remote)
	if rec.Code != http.StatusForbidden {
		t.Fatal("remote MCP edit was not rejected", rec.Code)
	}
	request("PUT", "config", string(data))
	redacted := request("GET", "config", "")
	request("PUT", "config", redacted)
	if !strings.Contains(request("GET", "mcp/servers", ""), "remote") {
		t.Fatal("missing saved server")
	}
	if os.Getenv("Q_TEST_MCP_KEYRING") == "1" {
		action := func(name string, values map[string]string) {
			payload, _ := json.Marshal(map[string]any{"server": cfg.Tools.MCPServers[1], "values": values})
			request("POST", "mcp/servers/remote/"+name, string(payload))
		}
		defer action("logout", nil)
		action("credentials", map[string]string{"token": "vault-secret-marker"})
		request("GET", "config", "")
	}
	disk, err := os.ReadFile(a.configPath)
	if err != nil || !strings.Contains(string(disk), "secret-marker") || strings.Contains(string(disk), "vault-secret-marker") || strings.Contains(string(disk), "••••") {
		t.Fatal("invalid saved credential representation", err)
	}
}
