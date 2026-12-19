package task

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/snowmerak/q/v2/pkg/app/config"
	"github.com/zalando/go-keyring"
)

const mcpService = "snowmerak.q.mcp"

var (
	errMissingSecret   = errors.New("missing_secret")
	errCredentialStore = errors.New("credential_store_unavailable")
	errMCPAuth         = errors.New("auth_required")
	errMCPScope        = errors.New("insufficient_scope")
	errMCPDenied       = errors.New("access_denied")
	errMCPChanged      = errors.New("server_changed")
	errMCPAction       = errors.New("invalid_action")
)

// The account binds every credential to the workspace and exact server
// definition. Repointing an ID cannot forward the old credential.
func credentialID(dir string, s config.MCPServerConfig) string {
	b, _ := json.Marshal([]any{dir, s.ID, s.URL, s.Auth})
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

type mcpVault interface {
	Get(string, string) (string, error)
	Set(string, string, string) error
	Delete(string, string) error
}
type systemVault struct{}

func (systemVault) Get(s, k string) (string, error) { return keyring.Get(s, k) }
func (systemVault) Set(s, k, v string) error        { return keyring.Set(s, k, v) }
func (systemVault) Delete(s, k string) error        { return keyring.Delete(s, k) }

type mcpCredentials struct {
	mu           sync.Mutex // serializes refresh, rotation, and deletion
	vault        mcpVault
	key          string
	grant        *oauthGrant
	registration oauthRegistration
}

func (c *mcpCredentials) remove() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.grant = nil
	c.registration = oauthRegistration{}
	err := c.vault.Delete(mcpService, c.key)
	if err != nil && !errors.Is(err, keyring.ErrNotFound) {
		return errCredentialStore
	}
	return nil
}

func (c *mcpCredentials) saveStatic(a *config.MCPAuth, values map[string]string) error {
	if _, err := staticHeaders(a, values); err != nil {
		return err
	}
	data, err := json.Marshal(values)
	if err != nil || c.vault.Set(mcpService, c.key, string(data)) != nil {
		return errCredentialStore
	}
	return nil
}

func (c *mcpCredentials) headers(a *config.MCPAuth) (http.Header, error) {
	var values map[string]string
	if a.Source == "keyring" {
		raw, err := c.vault.Get(mcpService, c.key)
		if errors.Is(err, keyring.ErrNotFound) {
			return nil, errMissingSecret
		}
		if err != nil || json.Unmarshal([]byte(raw), &values) != nil {
			return nil, errCredentialStore
		}
	}
	return staticHeaders(a, values)
}

func staticHeaders(a *config.MCPAuth, values map[string]string) (http.Header, error) {
	h := make(http.Header)
	used := 0
	get := func(name, env string) string {
		used++
		if a.Source == "keyring" {
			return values[name]
		}
		return os.Getenv(env)
	}
	valid := func(v string) bool {
		return strings.TrimSpace(v) != "" && !strings.ContainsFunc(v, func(r rune) bool { return r < 32 || r == 127 })
	}
	switch a.Type {
	case "bearer":
		v := get("token", a.TokenEnv)
		if !valid(v) || strings.Contains(v, " ") {
			return nil, errMissingSecret
		}
		h.Set("Authorization", "Bearer "+v)
	case "basic":
		u, p := get("username", a.UsernameEnv), get("password", a.PasswordEnv)
		if !valid(u) || !valid(p) || strings.Contains(u, ":") {
			return nil, errMissingSecret
		}
		(&http.Request{Header: h}).SetBasicAuth(u, p)
	case "headers":
		for k, env := range a.HeadersEnv {
			h.Set(k, get(k, env))
		}
		for _, k := range a.HeaderNames {
			h.Set(k, get(k, ""))
		}
		for _, vs := range h {
			if !valid(vs[0]) {
				return nil, errMissingSecret
			}
		}
	default:
		return nil, errMCPAction
	}
	if a.Source == "keyring" && len(values) != used {
		return nil, errMCPAction
	}
	return h, nil
}

type mcpRoundTrip func(*http.Request) (*http.Response, error)

func (f mcpRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func noMCPRedirect(*http.Request, []*http.Request) error                 { return http.ErrUseLastResponse }

// Do not let the SDK replay tools/call after authorization. Only an explicit
// login operation may invoke the browser. No credentials go to discovery.
func (e *mcpEntry) httpClient() (*http.Client, error) {
	s := e.config
	if err := s.ValidateAuth(); err != nil {
		return nil, errMCPAction
	}
	var headers http.Header
	var err error
	switch s.AuthType() {
	case "none":
	case "oauth":
		if err = e.creds.restore(); err != nil {
			return nil, err
		}
	default:
		if headers, err = e.creds.headers(s.Auth); err != nil {
			return nil, err
		}
	}
	client := &http.Client{Timeout: 60 * time.Second, CheckRedirect: noMCPRedirect}
	if s.AuthType() == "none" {
		client.CheckRedirect = nil
	}
	client.Transport = mcpRoundTrip(func(req *http.Request) (*http.Response, error) {
		if (s.AuthType() != "none" && req.URL.String() != s.URL) || e.ctx.Err() != nil && req.Method != http.MethodDelete {
			return nil, errMCPChanged
		}
		req = req.Clone(req.Context())
		for k, v := range headers {
			req.Header.Set(k, v[0])
		}
		if s.AuthType() == "oauth" {
			token, err := e.creds.accessToken(req.Context(), e)
			if err != nil {
				e.fail(err, nil)
				return nil, err
			}
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := e.manager.transport.RoundTrip(req)
		if err == nil && (resp.StatusCode == 401 || resp.StatusCode == 403) {
			challenge := parseChallenge(resp.Header)
			cause := errMCPAuth
			if resp.StatusCode == 403 {
				cause = errMCPDenied
				if challenge["error"] == "insufficient_scope" {
					cause = errMCPScope
				}
			}
			var scopes []string
			if s.AuthType() == "oauth" && cause == errMCPScope {
				scopes = strings.Fields(challenge["scope"])
				if !validMCPScopes(scopes) {
					scopes = nil
				}
			}
			e.fail(cause, scopes)
		}
		return resp, err
	})
	return client, nil
}

func safeMCPError(err error) string {
	for _, safe := range []error{errMissingSecret, errCredentialStore, errMCPAuth, errMCPScope, errMCPDenied, errMCPChanged, errMCPAction, errOAuthDiscovery, errOAuthIssuer, errOAuthClientID, errOAuthRegistration, errOAuthToken, errOAuthBrowser} {
		if errors.Is(err, safe) {
			return safe.Error()
		}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "timeout"
	}
	return "connection_failed"
}
