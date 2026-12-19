package task

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/snowmerak/q/v2/pkg/app/config"
	"github.com/zalando/go-keyring"
)

type testVault struct {
	mu     sync.Mutex
	values map[string]string
	locked bool
}

func (v *testVault) Set(_, k, data string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.locked {
		return errors.New("locked")
	}
	if v.values == nil {
		v.values = map[string]string{}
	}
	v.values[k] = data
	return nil
}
func (v *testVault) Get(_, k string) (string, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if val, ok := v.values[k]; ok {
		return val, nil
	}
	return "", keyring.ErrNotFound
}
func (v *testVault) Delete(_, k string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	delete(v.values, k)
	return nil
}

func testMCPHandler() http.Handler {
	server := mcp.NewServer(&mcp.Implementation{Name: "test", Version: "1.0"}, nil)
	mcp.AddTool(server, &mcp.Tool{Name: "echo"}, func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "ok"}}}, nil, nil
	})
	return mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{JSONResponse: true})
}

func TestMCPStaticLifecycle(t *testing.T) {
	var requests atomic.Int32
	handler := testMCPHandler()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Header.Get("Authorization") != "Bearer local-test-token" {
			t.Errorf("missing credential on %s", r.Method)
			w.WriteHeader(401)
			return
		}
		handler.ServeHTTP(w, r)
	}))
	defer srv.Close()
	v := &testVault{}
	mgr := NewMCPManagerForDataDir(t.TempDir())
	mgr.transport = srv.Client().Transport
	mgr.vault = v
	defer mgr.Close()
	cfg := config.MCPServerConfig{ID: "demo", Enabled: true, Transport: "http", URL: srv.URL + "/mcp", Auth: &config.MCPAuth{Type: "bearer", Source: "keyring"}}
	statuses := mgr.Configure(t.Context(), []config.MCPServerConfig{cfg})
	if statuses[0].State != "missing_secret" || requests.Load() != 0 {
		t.Fatal(statuses)
	}
	stale := cfg
	stale.URL += "/wrong"
	if err := mgr.Action(t.Context(), cfg.ID, "credentials", &stale, map[string]string{"token": "local-test-token"}); !errors.Is(err, errMCPChanged) {
		t.Fatal(err)
	}
	if err := mgr.Action(t.Context(), cfg.ID, "credentials", &cfg, map[string]string{"token": "local-test-token"}); err != nil {
		t.Fatal(err)
	}
	if len(mgr.Tools()) != 1 {
		t.Fatal(mgr.Status())
	}
	tool := mgr.Tools()[0]
	out, err := tool.Handler(t.Context(), CallContext{}, "{}")
	if err != nil || out.Content != "ok" {
		t.Fatal(out, err)
	}
	key := credentialID(mgr.dir, cfg)
	if _, err := v.Get(mcpService, key); err != nil {
		t.Fatal(err)
	}
	if err := mgr.Action(t.Context(), cfg.ID, "logout", &cfg, nil); err != nil {
		t.Fatal(err)
	}
	n := requests.Load()
	out, _ = tool.Handler(t.Context(), CallContext{}, "{}")
	if !out.IsError || len(mgr.Tools()) != 0 || requests.Load() != n {
		t.Fatal("old tool still active")
	}
	if _, err := v.Get(mcpService, key); err == nil {
		t.Fatal("credential retained")
	}
}

func TestMCPHeaders(t *testing.T) {
	t.Setenv("Q_TEST_MCP", "test-secret")
	t.Setenv("Q_TEST_USER", "user")
	for _, tt := range []struct {
		auth          config.MCPAuth
		header, value string
	}{
		{config.MCPAuth{Type: "basic", UsernameEnv: "Q_TEST_USER", PasswordEnv: "Q_TEST_MCP"}, "Authorization", "Basic dXNlcjp0ZXN0LXNlY3JldA=="},
		{config.MCPAuth{Type: "headers", HeadersEnv: map[string]string{"X-Api-Key": "Q_TEST_MCP"}}, "X-Api-Key", "test-secret"},
		{config.MCPAuth{Type: "bearer", TokenEnv: "Q_TEST_MCP"}, "Authorization", "Bearer test-secret"},
	} {
		var calls atomic.Int32
		m := NewMCPManagerForDataDir(t.TempDir())
		m.transport = mcpRoundTrip(func(r *http.Request) (*http.Response, error) {
			if r.Header.Get(tt.header) != tt.value || r.URL.Host != "example.com" {
				t.Fatalf("unexpected %s credential or target", tt.auth.Type)
			}
			calls.Add(1)
			return &http.Response{StatusCode: 307, Header: http.Header{"Location": {"https://other.example/"}}, Body: http.NoBody}, nil
		})
		e := m.entry(config.MCPServerConfig{Transport: "http", Auth: &tt.auth, URL: "https://example.com/mcp"})
		client, err := e.httpClient()
		if err != nil {
			t.Fatal(err)
		}
		for _, method := range []string{"POST", "GET", "DELETE"} {
			req, _ := http.NewRequest(method, e.config.URL, nil)
			resp, err := client.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if req.Header.Get(tt.header) != "" {
				t.Fatal("mutated caller request")
			}
		}
		if calls.Load() != 3 {
			t.Fatal(calls.Load())
		}
		e.close()
	}
}

func TestMCPOAuthLoginRefreshAndScope(t *testing.T) {
	var tokenCalls, toolCalls, logins atomic.Int32
	var base string
	var deny atomic.Bool
	handler := testMCPHandler()
	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != "/mcp" && r.Header.Get("Authorization") != "" {
			t.Error("access token escaped to authorization server")
		}
		switch r.URL.Path {
		case "/mcp":
			if r.Header.Get("Authorization") == "" {
				if r.Method != "GET" {
					t.Error("unauthenticated MCP call")
				}
				w.Header().Set("WWW-Authenticate", `Bearer resource_metadata="`+base+`/prm", scope="read"`)
				w.WriteHeader(401)
				return
			}
			if r.Method == "POST" && deny.Load() {
				toolCalls.Add(1)
				w.Header().Set("WWW-Authenticate", `Bearer error="insufficient_scope", scope="write"`)
				w.WriteHeader(403)
				io.WriteString(w, "SENSITIVE TEST DIAGNOSTIC")
				return
			}
			handler.ServeHTTP(w, r)
		case "/prm":
			fmt.Fprintf(w, `{"resource":%q,"authorization_servers":[%q]}`, base+"/mcp", base)
		case "/.well-known/oauth-authorization-server":
			fmt.Fprintf(w, `{"issuer":%q,"authorization_endpoint":%q,"token_endpoint":%q,"code_challenge_methods_supported":["S256"],"authorization_response_iss_parameter_supported":true,"scopes_supported":["offline_access"]}`, base, base+"/auth", base+"/token")
		case "/token":
			tokenCalls.Add(1)
			if r.FormValue("client_id") != "q-test" || r.FormValue("resource") != base+"/mcp" {
				t.Error("missing token request binding")
			}
			if r.FormValue("grant_type") == "refresh_token" {
				if r.FormValue("refresh_token") != "r1" {
					t.Error("wrong refresh token")
				}
				io.WriteString(w, `{"access_token":"a2","refresh_token":"r2","expires_in":3600,"token_type":"Bearer"}`)
			} else {
				if r.FormValue("code") != "ok" || r.FormValue("code_verifier") == "" {
					t.Error("missing code or verifier")
				}
				io.WriteString(w, `{"access_token":"a1","refresh_token":"r1","expires_in":3600,"token_type":"Bearer"}`)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()
	base = ts.URL
	vault := &testVault{}
	dir := t.TempDir()
	cfg := config.MCPServerConfig{ID: "oauth", Transport: "http", Enabled: true, URL: base + "/mcp", Auth: &config.MCPAuth{Type: "oauth", Issuer: base, ClientID: "q-test"}}
	manager := func() *MCPManager {
		m := NewMCPManagerForDataDir(dir)
		m.vault = vault
		m.transport = ts.Client().Transport
		m.oauthClient = ts.Client()
		m.openBrowser = func(raw string) error {
			logins.Add(1)
			u, _ := url.Parse(raw)
			q := u.Query()
			if q.Get("resource") != cfg.URL || q.Get("code_challenge_method") != "S256" || q.Get("state") == "" || q.Get("scope") != "offline_access read" {
				t.Error("bad authorization request")
			}
			for _, pair := range [][2]string{{"wrong", base}, {q.Get("state"), base + "/wrong"}, {q.Get("state"), base}} {
				r, err := http.Get(q.Get("redirect_uri") + "?code=ok&state=" + url.QueryEscape(pair[0]) + "&iss=" + url.QueryEscape(pair[1]))
				if err != nil {
					return err
				}
				r.Body.Close()
				if (r.StatusCode == 200) != (pair[0] == q.Get("state") && pair[1] == base) {
					t.Error("incorrect callback validation")
				}
			}
			return nil
		}
		m.Configure(t.Context(), []config.MCPServerConfig{cfg})
		return m
	}
	m := manager()
	defer m.Close()
	if logins.Load() != 0 || m.Status()[0].State != "auth_required" {
		t.Fatal(m.Status())
	}
	if err := m.Action(t.Context(), cfg.ID, "login", &cfg, nil); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && m.Status()[0].Error == "" && len(m.Tools()) == 0 {
		time.Sleep(10 * time.Millisecond)
	}
	if len(m.Tools()) != 1 || tokenCalls.Load() != 1 {
		t.Fatalf("login: %+v, requests %d", m.Status(), tokenCalls.Load())
	}
	e := m.servers[cfg.ID]
	e.creds.mu.Lock()
	e.creds.grant.Token.Expiry = time.Now().Add(-time.Minute)
	e.creds.mu.Unlock()
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			token, err := e.creds.accessToken(t.Context(), e)
			if err != nil || token != "a2" {
				t.Error("refresh failed", err)
			}
		})
	}
	wg.Wait()
	if tokenCalls.Load() != 2 {
		t.Fatal("duplicate refresh", tokenCalls.Load())
	}
	m.Close()
	restored := manager()
	defer restored.Close()
	if len(restored.Tools()) != 1 || logins.Load() != 1 {
		t.Fatal(restored.Status())
	}
	deny.Store(true)
	out, _ := restored.Tools()[0].Handler(t.Context(), CallContext{}, "{}")
	data, _ := json.Marshal(restored.Status())
	if !out.IsError || strings.Contains(out.Content+string(data), "SENSITIVE") || toolCalls.Load() != 1 || logins.Load() != 1 || restored.Status()[0].State != "insufficient_scope" {
		t.Fatalf("retry or disclosure: %+v %s calls=%d", out, data, toolCalls.Load())
	}
}

func TestMCPSystemVault(t *testing.T) {
	if os.Getenv("Q_TEST_MCP_KEYRING") != "1" {
		t.Skip("opt in with Q_TEST_MCP_KEYRING=1")
	}
	s := config.MCPServerConfig{ID: "test", URL: "https://example.invalid/mcp", Auth: &config.MCPAuth{Type: "bearer", Source: "keyring"}}
	c := &mcpCredentials{vault: systemVault{}, key: credentialID(t.TempDir(), s)}
	if err := c.saveStatic(s.Auth, map[string]string{"token": "test-only"}); err != nil {
		t.Fatal(err)
	}
	defer c.remove()
	if h, err := c.headers(s.Auth); err != nil || h.Get("Authorization") != "Bearer test-only" {
		t.Fatal("failed to read credential", err)
	}
	if err := c.remove(); err != nil {
		t.Fatal(err)
	}
	if _, err := c.headers(s.Auth); !errors.Is(err, errMissingSecret) {
		t.Fatal("credential was not deleted", err)
	}
}

func TestMCPOAuthFailureAndMemory(t *testing.T) {
	m := NewMCPManagerForDataDir(t.TempDir())
	v := &testVault{locked: true}
	m.vault = v
	defer m.Close()
	s := config.MCPServerConfig{ID: "test", Transport: "http", Enabled: true, URL: "https://example.com/mcp", Auth: &config.MCPAuth{Type: "oauth", Issuer: "https://auth.example.com", ClientID: "client"}}
	e := m.entry(s)
	defer e.close()
	grant := &oauthGrant{Resource: s.URL, TokenURL: s.Auth.Issuer + "/token"}
	grant.Token.AccessToken = "test"
	grant.Token.RefreshToken = "r1"
	e.creds.saveGrant(e, grant)
	if !e.status.MemoryOnly || len(v.values) != 0 {
		t.Fatal("expected memory-only mode")
	}
	if token, err := e.creds.accessToken(t.Context(), e); err != nil || token != "test" {
		t.Fatal("failed memory-only read")
	}
	grant.Token.Expiry = time.Now().Add(-time.Hour)
	v.locked = false
	e.creds.saveGrant(e, grant)
	var calls int
	m.oauthClient = &http.Client{Transport: mcpRoundTrip(func(req *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 400, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"error":"invalid_grant"}`))}, nil
	})}
	for range 2 {
		if _, err := e.creds.accessToken(t.Context(), e); !errors.Is(err, errMCPAuth) {
			t.Fatal("expected reauthorization", err)
		}
	}
	if calls != 1 || e.creds.grant != nil || len(v.values) != 0 {
		t.Fatal("invalid grant retained or retried")
	}
}

func TestMCPUnauthenticatedAndIsolation(t *testing.T) {
	srv := httptest.NewServer(testMCPHandler())
	defer srv.Close()
	m := NewMCPManager()
	defer m.Close()
	good := config.MCPServerConfig{ID: "good", Transport: "http", Enabled: true, URL: srv.URL}
	bad := config.MCPServerConfig{ID: "bad", Transport: "http", Enabled: true, URL: "https://example.invalid/mcp", Auth: &config.MCPAuth{Type: "bearer", TokenEnv: "Q_TEST_MCP_MISSING"}}
	t.Setenv(bad.Auth.TokenEnv, "")
	m.Configure(t.Context(), []config.MCPServerConfig{good, bad})
	if len(m.Tools()) != 1 || m.Status()[1].State != "missing_secret" {
		t.Fatal(m.Status())
	}
	old := m.Tools()[0]
	bad.Enabled = false
	m.Configure(t.Context(), []config.MCPServerConfig{good, bad})
	if out, err := old.Handler(t.Context(), CallContext{}, "{}"); err != nil || out.Content != "ok" {
		t.Fatal("unrelated server invalidated", err)
	}
}

func TestMCPOAuthDiscoveryAndCancel(t *testing.T) {
	const issuer = "https://auth.example.org"
	const target = "https://tools.example.org/mcp"
	s := config.MCPServerConfig{Enabled: true, ID: "auth", Transport: "http", URL: target, Auth: &config.MCPAuth{Type: "oauth", ClientID: "q", Issuer: issuer}}
	for _, variant := range []string{"well-known", "wrong-resource", "wrong-issuer", "foreign-metadata", "no-pkce", "foreign-token"} {
		t.Run(variant, func(t *testing.T) {
			m := NewMCPManagerForDataDir(t.TempDir())
			defer m.Close()
			m.vault = &testVault{}
			opened := make(chan struct{}, 1)
			m.openBrowser = func(string) error { opened <- struct{}{}; return nil }
			m.oauthClient = &http.Client{Transport: mcpRoundTrip(func(r *http.Request) (*http.Response, error) {
				h := make(http.Header)
				h.Set("Content-Type", "application/json")
				code := 200
				body := ""
				switch r.URL.String() {
				case target:
					code = 401
					if variant == "foreign-metadata" {
						h.Set("WWW-Authenticate", `Bearer resource_metadata="https://elsewhere.example.com/prm"`)
					}
				case "https://tools.example.org/.well-known/oauth-protected-resource/mcp", issuer + "/.well-known/oauth-authorization-server":
					code = 404
				case "https://tools.example.org/.well-known/oauth-protected-resource":
					resource := target
					if variant == "wrong-resource" {
						resource += "/other"
					}
					body = fmt.Sprintf(`{"resource":%q,"authorization_servers":[%q]}`, resource, issuer)
				case issuer + "/.well-known/openid-configuration":
					iss, token, method := issuer, issuer+"/token", "S256"
					switch variant {
					case "wrong-issuer":
						iss += "/"
					case "no-pkce":
						method = "plain"
					case "foreign-token":
						token = "https://elsewhere.example.com/token"
					}
					body = fmt.Sprintf(`{"issuer":%q,"authorization_endpoint":%q,"token_endpoint":%q,"code_challenge_methods_supported":[%q]}`, iss, issuer+"/authorize", token, method)
				default:
					t.Error("unexpected outbound request", r.URL)
					code = 400
				}
				return &http.Response{StatusCode: code, Header: h, Body: io.NopCloser(strings.NewReader(body))}, nil
			})}
			m.Configure(t.Context(), []config.MCPServerConfig{s})
			if variant != "well-known" {
				if _, _, _, err := m.servers[s.ID].discover(t.Context()); !errors.Is(err, errOAuthDiscovery) {
					t.Fatal("accepted unsafe metadata", err)
				}
				return
			}
			for range 2 {
				if err := m.Action(t.Context(), s.ID, "login", &s, nil); err != nil {
					t.Fatal(err)
				}
			}
			select {
			case <-opened:
			case <-time.After(3 * time.Second):
				t.Fatal("browser never opened", m.Status())
			}
			old := m.servers[s.ID]
			if err := m.Action(t.Context(), s.ID, "cancel", &s, nil); err != nil {
				t.Fatal(err)
			}
			if old.ctx.Err() == nil || m.Status()[0].State != "auth_required" {
				t.Fatal("did not cancel login", m.Status())
			}
		})
	}
}

// Opt in with a public endpoint URL. Probe metadata only, never register,
// open a browser, persist credentials, or call an MCP tool.
func TestMCPLiveOAuthDiscovery(t *testing.T) {
	endpoint := os.Getenv("Q_TEST_MCP_DISCOVERY_URL")
	if endpoint == "" {
		t.Skip("set Q_TEST_MCP_DISCOVERY_URL to probe a public endpoint")
	}
	s := config.MCPServerConfig{ID: "live", Transport: "http", Enabled: true, URL: endpoint, Auth: &config.MCPAuth{Type: "oauth"}}
	if err := s.ValidateAuth(); err != nil {
		t.Fatal(err)
	}
	m := NewMCPManagerForDataDir(t.TempDir())
	defer m.Close()
	e := m.entry(s)
	defer e.close()
	tr := m.oauthClient.Transport
	m.oauthClient.Transport = mcpRoundTrip(func(r *http.Request) (*http.Response, error) {
		if r.Method != "GET" {
			t.Fatal("discovery attempted a write")
		}
		resp, err := tr.RoundTrip(r)
		if err == nil {
			t.Log(r.URL.Host, resp.StatusCode)
		} else {
			t.Logf("network error: %T", err)
		}
		return resp, err
	})
	_, meta, _, err := e.discover(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(meta.AuthorizationEndpoint)
	t.Logf("issuer %s, login host %s, same-origin DCR %t", meta.Issuer, u.Host, sameHTTPSOrigin(meta.RegistrationEndpoint, meta.Issuer))
}
