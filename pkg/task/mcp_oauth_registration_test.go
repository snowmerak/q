package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/oauthex"
	"github.com/snowmerak/q/v2/pkg/app/config"
)

func oauthTestResponse(code int, body string) *http.Response {
	return &http.Response{StatusCode: code, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}
}

// Simulate a POST-only MCP server whose sign-in page lives on its parent
// domain. The browser uses the real ephemeral loopback callback.
func TestMCPDynamicRegistration(t *testing.T) {
	const base = "https://api.example.org"
	const endpoint = base + "/mcp-workspace"
	const login = "https://example.org/connect/authorize"
	s := config.MCPServerConfig{ID: "demo", URL: endpoint, Transport: "http", Enabled: true, Auth: &config.MCPAuth{Type: "oauth"}}
	m := NewMCPManagerForDataDir(t.TempDir())
	defer m.Close()
	m.vault = &testVault{}
	var redirect string
	var registrations, exchanges int
	m.oauthClient = &http.Client{CheckRedirect: noMCPRedirect, Transport: mcpRoundTrip(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("Authorization") != "" {
			t.Fatal("unexpected authorization header")
		}
		switch r.Method + " " + r.URL.String() {
		case "GET " + endpoint:
			return oauthTestResponse(405, ""), nil
		case "GET " + base + "/.well-known/oauth-protected-resource/mcp-workspace":
			return oauthTestResponse(200, fmt.Sprintf(`{"resource":%q,"authorization_servers":[%q]}`, endpoint, base)), nil
		case "GET " + base + "/.well-known/oauth-authorization-server":
			return oauthTestResponse(200, fmt.Sprintf(`{"issuer":%q,"authorization_endpoint":%q,"token_endpoint":%q,"registration_endpoint":%q,"response_types_supported":["code"],"grant_types_supported":["authorization_code","refresh_token"],"code_challenge_methods_supported":["S256"],"token_endpoint_auth_methods_supported":["none"]}`, base, login, base+"/token", base+"/register")), nil
		case "POST " + base + "/register":
			registrations++
			var d oauthex.ClientRegistrationMetadata
			if json.NewDecoder(r.Body).Decode(&d) != nil || d.TokenEndpointAuthMethod != "none" || !slices.Equal(d.GrantTypes, []string{"authorization_code", "refresh_token"}) || len(d.RedirectURIs) != 1 || !slices.Equal(d.ResponseTypes, []string{"code"}) {
				t.Fatal("incorrect client registration")
			}
			redirect = d.RedirectURIs[0]
			u, err := url.Parse(redirect)
			if err != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" || u.Port() == "" || u.Path != mcpCallbackPath {
				t.Fatal("unexpected redirect")
			}
			return oauthTestResponse(201, fmt.Sprintf(`{"client_id":"q-dynamic","redirect_uris":[%q],"token_endpoint_auth_method":"none"}`, redirect)), nil
		case "POST " + base + "/token":
			exchanges++
			// Inspect the actual on-wire body, including any refresh parameters.
			data, readErr := io.ReadAll(r.Body)
			form, parseErr := url.ParseQuery(string(data))
			if readErr != nil || parseErr != nil {
				t.Fatal("invalid form body")
			}
			if form.Get("client_id") != "q-dynamic" || form.Get("client_secret") != "" || form.Get("resource") != endpoint {
				t.Fatal("token request bound to wrong client or resource")
			}
			if form.Get("grant_type") == "refresh_token" {
				if form.Get("refresh_token") != "refresh-1" {
					t.Fatal("refresh token missing")
				}
				return oauthTestResponse(200, `{"access_token":"renewed","expires_in":3600,"token_type":"Bearer"}`), nil
			}
			if form.Get("redirect_uri") != redirect || form.Get("code_verifier") == "" || form.Get("code") != "granted" {
				t.Fatal("invalid authorization code exchange")
			}
			return oauthTestResponse(200, `{"access_token":"issued","refresh_token":"refresh-1","expires_in":3600,"token_type":"Bearer"}`), nil
		default:
			t.Fatal("unexpected outbound request", r.URL)
		}
		return nil, errOAuthDiscovery
	})}
	m.openBrowser = func(raw string) error {
		u, _ := url.Parse(raw)
		q := u.Query()
		if !strings.HasPrefix(raw, login+"?") || q.Get("redirect_uri") != redirect || q.Get("resource") != endpoint || q.Get("client_id") != "q-dynamic" || q.Get("code_challenge_method") != "S256" {
			t.Fatal("invalid browser URL")
		}
		resp, err := http.Get(redirect + "?code=granted&state=" + url.QueryEscape(q.Get("state")))
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Fatal("callback rejected")
		}
		return nil
	}
	e := m.entry(s)
	defer e.close()
	grant, err := e.authorize(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	grant.Token.Expiry = time.Now().Add(-time.Hour)
	e.creds.saveGrant(e, grant)
	restored := m.entry(s)
	defer restored.close()
	if err := restored.creds.restore(); err != nil {
		t.Fatal(err)
	}
	if token, err := restored.creds.accessToken(t.Context(), restored); err != nil || token != "renewed" {
		t.Fatal("refresh after restart failed", err)
	}
	if _, err := restored.authorize(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	if exchanges != 3 || registrations != 1 {
		t.Fatalf("register=%d token=%d", registrations, exchanges)
	}
}

func TestMCPRegistrationGuards(t *testing.T) {
	const issuer = "https://api.example.org"
	for _, bad := range []string{"http://example.org", "https://other.example.org", "https://example.org.attacker.com", "https://example.org@evil.com", "https://example.org:8080", "https://example.org/#fragment", "https://127.0.0.1", "https://example.org/auth?redirect_uri=evil"} {
		if allowedMCPLogin(bad, issuer) {
			t.Fatal("unsafe login", bad)
		}
	}
	if allowedMCPLogin("https://github.io", "https://app.github.io") {
		t.Fatal("public suffix accepted")
	}
	m := NewMCPManagerForDataDir(t.TempDir())
	defer m.Close()
	e := m.entry(config.MCPServerConfig{ID: "demo", URL: issuer + "/mcp", Transport: "http", Auth: &config.MCPAuth{Type: "oauth"}})
	defer e.close()
	if _, err := e.chooseIssuer([]string{issuer, "https://issuer.example.org"}); !errors.Is(err, errOAuthIssuer) || len(e.status.Issuers) != 2 {
		t.Fatal("multiple issuers must require a choice")
	}
	meta := &oauthex.AuthServerMeta{Issuer: issuer}
	if _, _, err := e.oauthListener(t.Context(), meta); !errors.Is(err, errOAuthClientID) {
		t.Fatal(err)
	}
	meta.RegistrationEndpoint = "https://example.org/register"
	if _, _, err := e.oauthListener(t.Context(), meta); !errors.Is(err, errOAuthDiscovery) {
		t.Fatal("foreign registration accepted")
	}
	meta.RegistrationEndpoint = issuer + "/register"
	for _, body := range []string{`{"client_id":"id","client_secret":"secret"}`, `{"client_id":"id","redirect_uris":["https://evil.example.com"]}`, `{"client_id":"id","token_endpoint_auth_method":"client_secret_post"}`, `{}`} {
		m.oauthClient = &http.Client{Transport: mcpRoundTrip(func(*http.Request) (*http.Response, error) { return oauthTestResponse(201, body), nil })}
		if _, _, err := e.oauthListener(t.Context(), meta); !errors.Is(err, errOAuthRegistration) {
			t.Fatal("invalid registration accepted", err)
		}
	}
}
