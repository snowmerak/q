package task

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/oauthex"
	"github.com/snowmerak/q/v2/pkg/app/config"
	"golang.org/x/net/publicsuffix"
)

// Only the browser may leave the issuer origin, and only for the
// issuer's own registrable parent (e.g. api.example.org -> example.org).
func allowedMCPLogin(raw, issuer string) bool {
	if strings.ContainsAny(raw, "\\ \r\n\t#") {
		return false
	}
	u, err := url.Parse(raw)
	b, be := url.Parse(issuer)
	if err != nil || be != nil || u.Scheme != "https" || u.User != nil || u.Port() != b.Port() {
		return false
	}
	// AuthCodeURL appends parameters to existing query strings. A metadata
	// endpoint must not supply competing values for Q's PKCE request.
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return false
	}
	for _, k := range []string{"state", "client_id", "redirect_uri", "response_type", "scope", "resource", "code_challenge", "code_challenge_method"} {
		if query.Has(k) {
			return false
		}
	}
	if sameHTTPSOrigin(raw, issuer) {
		return true
	}
	if net.ParseIP(b.Hostname()) != nil || net.ParseIP(u.Hostname()) != nil {
		return false
	}
	parent, err := publicsuffix.EffectiveTLDPlusOne(strings.ToLower(b.Hostname()))
	return err == nil && strings.EqualFold(parent, u.Hostname())
}

func (e *mcpEntry) chooseIssuer(advertised []string) (string, error) {
	if len(advertised) > 32 {
		return "", errOAuthDiscovery
	}
	var options []string
	for _, issuer := range advertised {
		if config.ValidMCPIssuer(issuer) && !slices.Contains(options, issuer) {
			options = append(options, issuer)
		}
	}
	if pinned := e.config.Auth.Issuer; pinned != "" {
		if !slices.Contains(options, pinned) {
			return "", errOAuthDiscovery
		}
		return pinned, nil
	}
	switch len(options) {
	case 0:
		return "", errOAuthDiscovery
	case 1:
		return options[0], nil
	default:
		e.manager.mu.Lock()
		e.status.Issuers = options
		e.manager.mu.Unlock()
		return "", errOAuthIssuer
	}
}

// A public registration is scoped to the saved server, issuer and exact
// loopback redirect. Never bind the listener to a metadata-provided host.
type oauthRegistration struct {
	Issuer   string
	ClientID string
	Port     int
}

func (e *mcpEntry) oauthListener(ctx context.Context, meta *oauthex.AuthServerMeta) (net.Listener, oauthRegistration, error) {
	reg := oauthRegistration{Issuer: meta.Issuer, ClientID: e.config.Auth.ClientID}
	if reg.ClientID == "" {
		e.creds.mu.Lock()
		cached := e.creds.registration
		e.creds.mu.Unlock()
		if cached.Issuer == meta.Issuer && config.ValidMCPClientID(cached.ClientID) && cached.Port >= 1024 && cached.Port <= 65535 {
			if ln, err := net.Listen("tcp4", "127.0.0.1:"+strconv.Itoa(cached.Port)); err == nil {
				return ln, cached, nil
			}
		}
		if meta.RegistrationEndpoint == "" {
			return nil, reg, errOAuthClientID
		}
		if !sameHTTPSOrigin(meta.RegistrationEndpoint, meta.Issuer) {
			return nil, reg, errOAuthDiscovery
		}
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, reg, errOAuthBrowser
	}
	if reg.ClientID != "" {
		return ln, reg, nil
	}

	redirect := "http://" + ln.Addr().String() + mcpCallbackPath
	request := &oauthex.ClientRegistrationMetadata{
		ClientName: "Q", RedirectURIs: []string{redirect}, TokenEndpointAuthMethod: "none",
		GrantTypes: []string{"authorization_code"}, ResponseTypes: []string{"code"},
	}
	if len(meta.GrantTypesSupported) == 0 || slices.Contains(meta.GrantTypesSupported, "refresh_token") {
		request.GrantTypes = append(request.GrantTypes, "refresh_token")
	}
	// The SDK reads the full registration response. Cap the untrusted body.
	client := *e.manager.oauthClient
	transport := client.Transport
	if transport == nil {
		transport = http.DefaultTransport
	}
	client.Transport = mcpRoundTrip(func(r *http.Request) (*http.Response, error) {
		resp, err := transport.RoundTrip(r)
		if err == nil {
			resp.Body = struct {
				io.Reader
				io.Closer
			}{io.LimitReader(resp.Body, 64<<10), resp.Body}
		}
		return resp, err
	})
	result, err := oauthex.RegisterClient(ctx, meta.RegistrationEndpoint, request, &client)
	if err != nil || result == nil || !config.ValidMCPClientID(result.ClientID) || result.ClientSecret != "" ||
		(result.TokenEndpointAuthMethod != "" && result.TokenEndpointAuthMethod != "none") ||
		(len(result.RedirectURIs) > 0 && !slices.Equal(result.RedirectURIs, request.RedirectURIs)) {
		ln.Close()
		return nil, reg, errOAuthRegistration
	}
	reg.ClientID = result.ClientID
	reg.Port = ln.Addr().(*net.TCPAddr).Port
	e.creds.mu.Lock()
	if ctx.Err() == nil {
		e.creds.registration = reg
	}
	e.creds.mu.Unlock()
	return ln, reg, nil
}
