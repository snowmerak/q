package task

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/oauthex"
	"github.com/snowmerak/q/v2/pkg/app/config"
	"golang.org/x/oauth2"
)

var (
	errOAuthDiscovery    = errors.New("oauth_discovery_failed")
	errOAuthIssuer       = errors.New("oauth_issuer_required")
	errOAuthClientID     = errors.New("oauth_client_id_required")
	errOAuthRegistration = errors.New("oauth_registration_failed")
	errOAuthToken        = errors.New("oauth_token_failed")
	errOAuthBrowser      = errors.New("oauth_browser_failed")
)

type oauthGrant struct {
	Registration oauthRegistration
	Token        oauth2.Token
	TokenURL     string
	Resource     string
	Scopes       []string
}

func parseChallenge(h http.Header) map[string]string {
	challenges, err := oauthex.ParseWWWAuthenticate(h.Values("WWW-Authenticate"))
	if err == nil {
		for _, ch := range challenges {
			if ch.Scheme == "bearer" {
				return ch.Params
			}
		}
	}
	return nil
}

// Discovery is driven by remote metadata. Validate the address actually
// dialed, without a second DNS lookup or an ambient forwarding proxy.
func newOAuthClient() *http.Client {
	tr := &http.Transport{TLSHandshakeTimeout: 10 * time.Second, IdleConnTimeout: 30 * time.Second, ForceAttemptHTTP2: true}
	tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		if err != nil {
			return nil, err
		}
		d := net.Dialer{Timeout: 5 * time.Second}
		for _, ip := range ips {
			ip = ip.Unmap()
			if !ip.IsGlobalUnicast() || ip.IsPrivate() || netip.MustParsePrefix("100.64.0.0/10").Contains(ip) || ip.String() == "168.63.129.16" {
				continue
			}
			conn, err := d.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			if err == nil {
				return conn, nil
			}
		}
		return nil, errOAuthDiscovery
	}
	return &http.Client{Transport: tr, Timeout: 15 * time.Second, CheckRedirect: noMCPRedirect}
}
func sameHTTPSOrigin(raw, base string) bool {
	u, err := url.Parse(raw)
	b, be := url.Parse(base)
	return err == nil && be == nil && u.Scheme == "https" && b.Scheme == "https" && u.Hostname() != "" && u.User == nil && !strings.ContainsAny(raw, "\\ \r\n\t#") && strings.EqualFold(u.Host, b.Host)
}

func (e *mcpEntry) discover(ctx context.Context) (*oauthex.ProtectedResourceMetadata, *oauthex.AuthServerMeta, []string, error) {
	s := e.config
	client := e.manager.oauthClient
	probe, err := http.NewRequestWithContext(ctx, http.MethodGet, s.URL, nil)
	if err != nil {
		return nil, nil, nil, errOAuthDiscovery
	}
	probe.Header.Set("Accept", "text/event-stream")
	resp, err := client.Do(probe)
	if err != nil {
		return nil, nil, nil, errOAuthDiscovery
	}
	resp.Body.Close()
	challenge := parseChallenge(resp.Header)
	base := probe.URL.Scheme + "://" + probe.URL.Host
	wellKnown := base + "/.well-known/oauth-protected-resource"
	urls := []string{wellKnown + probe.URL.EscapedPath(), wellKnown}
	if target := challenge["resource_metadata"]; target != "" {
		urls = []string{target}
	}
	var resource *oauthex.ProtectedResourceMetadata
	for _, target := range urls {
		if !sameHTTPSOrigin(target, s.URL) {
			return nil, nil, nil, errOAuthDiscovery
		}
		resource, err = oauthex.GetProtectedResourceMetadata(ctx, target, s.URL, client)
		if err == nil && resource != nil {
			break
		}
	}
	if err != nil || resource == nil {
		return nil, nil, nil, errOAuthDiscovery
	}
	issuer, err := e.chooseIssuer(resource.AuthorizationServers)
	if err != nil {
		return nil, nil, nil, err
	}
	meta, err := auth.GetAuthServerMetadata(ctx, issuer, client)
	if err != nil || meta == nil || meta.Issuer != issuer || !slices.Contains(meta.CodeChallengeMethodsSupported, "S256") ||
		(len(meta.TokenEndpointAuthMethodsSupported) > 0 && !slices.Contains(meta.TokenEndpointAuthMethodsSupported, "none")) ||
		(len(meta.ResponseTypesSupported) > 0 && !slices.Contains(meta.ResponseTypesSupported, "code")) ||
		(len(meta.GrantTypesSupported) > 0 && !slices.Contains(meta.GrantTypesSupported, "authorization_code")) ||
		!allowedMCPLogin(meta.AuthorizationEndpoint, issuer) || !sameHTTPSOrigin(meta.TokenEndpoint, issuer) {
		return nil, nil, nil, errOAuthDiscovery
	}
	scopes := strings.Fields(challenge["scope"])
	if len(scopes) == 0 {
		scopes = resource.ScopesSupported
	}
	if slices.Contains(meta.ScopesSupported, "offline_access") {
		scopes = append(scopes, "offline_access")
	}
	return resource, meta, scopes, nil
}

// RFC 6749 scope-token is printable ASCII other than quote and backslash.
// Bound the remote scope list before exposing it or constructing a browser URL.
func validMCPScopes(scopes []string) bool {
	if len(scopes) > 128 {
		return false
	}
	size := 0
	for _, s := range scopes {
		size += len(s)
		if size > 4096 || s == "" || strings.ContainsFunc(s, func(r rune) bool { return r < 33 || r > 126 || r == '"' || r == '\\' }) {
			return false
		}
	}
	return true
}

func openMCPBrowser(raw string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", raw)
	case "darwin":
		cmd = exec.Command("open", raw)
	default:
		cmd = exec.Command("xdg-open", raw)
	}
	hideSubprocessWindow(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

const mcpCallbackPath = "/mcp/callback"

func (e *mcpEntry) authorize(ctx context.Context, extra []string) (*oauthGrant, error) {
	resource, meta, scopes, err := e.discover(ctx)
	if err != nil {
		return nil, err
	}
	e.creds.mu.Lock()
	if old := e.creds.grant; old != nil && old.Registration.Issuer == meta.Issuer {
		scopes = append(scopes, old.Scopes...)
	}
	e.creds.mu.Unlock()
	scopes = append(scopes, extra...)
	slices.Sort(scopes)
	scopes = slices.Compact(scopes)
	if !validMCPScopes(scopes) {
		return nil, errOAuthDiscovery
	}
	e.manager.mu.Lock()
	e.status.Scopes = scopes
	e.manager.mu.Unlock()
	ln, registration, err := e.oauthListener(ctx, meta)
	if err != nil {
		return nil, err
	}
	defer ln.Close()
	host := ln.Addr().String()
	cfg := oauth2.Config{
		ClientID: registration.ClientID, RedirectURL: "http://" + host + mcpCallbackPath, Scopes: scopes,
		Endpoint: oauth2.Endpoint{AuthURL: meta.AuthorizationEndpoint, TokenURL: meta.TokenEndpoint, AuthStyle: oauth2.AuthStyleInParams},
	}
	verifier, state := oauth2.GenerateVerifier(), rand.Text()
	result := make(chan string, 1)
	srv := &http.Server{ReadHeaderTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second, MaxHeaderBytes: 16384}
	srv.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		q, err := url.ParseQuery(r.URL.RawQuery)
		if err != nil || r.Method != "GET" || r.Host != host || r.URL.EscapedPath() != mcpCallbackPath ||
			len(q["state"]) != 1 || q.Get("state") != state || len(q["iss"]) > 1 || len(q["code"]) > 1 ||
			((meta.AuthorizationResponseIssParameterSupported || q.Has("iss")) && q.Get("iss") != meta.Issuer) {
			http.Error(w, "Invalid OAuth callback", 400)
			return
		}
		code := q.Get("code")
		if q.Has("error") {
			code = ""
		}
		select {
		case result <- code:
			io.WriteString(w, "Return to Q to check the connection. Quit this tab.")
		default:
			http.Error(w, "Already handled", 409)
		}
	})
	go func() { _ = srv.Serve(ln) }()
	defer srv.Close()
	authURL := cfg.AuthCodeURL(state, oauth2.S256ChallengeOption(verifier), oauth2.SetAuthURLParam("resource", resource.Resource))
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if e.manager.openBrowser(authURL) != nil {
		return nil, errOAuthBrowser
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case code := <-result:
		if code == "" {
			return nil, errMCPDenied
		}
		token, err := cfg.Exchange(context.WithValue(ctx, oauth2.HTTPClient, e.manager.oauthClient), code, oauth2.VerifierOption(verifier), oauth2.SetAuthURLParam("resource", resource.Resource))
		if err != nil || !token.Valid() || !strings.EqualFold(token.Type(), "Bearer") {
			return nil, errOAuthToken
		}
		if granted, ok := token.Extra("scope").(string); ok {
			scopes = strings.Fields(granted)
			if !validMCPScopes(scopes) {
				return nil, errOAuthToken
			}
		}
		return &oauthGrant{Registration: registration, Token: *token, TokenURL: meta.TokenEndpoint, Resource: resource.Resource, Scopes: scopes}, nil
	}
}

func (c *mcpCredentials) restore() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.grant != nil {
		return nil
	}
	raw, err := c.vault.Get(mcpService, c.key)
	var grant oauthGrant
	if err != nil || json.Unmarshal([]byte(raw), &grant) != nil || !validMCPScopes(grant.Scopes) {
		return errMCPAuth
	}
	c.grant = &grant
	c.registration = grant.Registration
	return nil
}

// Called with c.mu held. Large access tokens may exceed Credential Manager's
// record size. A refresh-only record can still restore that session.
func (c *mcpCredentials) saveGrant(e *mcpEntry, g *oauthGrant) {
	c.grant = g
	data, _ := json.Marshal(g)
	err := c.vault.Set(mcpService, c.key, string(data))
	if err != nil && g.Token.RefreshToken != "" {
		compact := *g
		compact.Token = oauth2.Token{RefreshToken: g.Token.RefreshToken}
		data, _ = json.Marshal(compact)
		err = c.vault.Set(mcpService, c.key, string(data))
	}
	if err != nil {
		_ = c.vault.Delete(mcpService, c.key)
	}
	e.manager.mu.Lock()
	e.status.MemoryOnly = err != nil
	e.manager.mu.Unlock()
}

func (c *mcpCredentials) accessToken(ctx context.Context, e *mcpEntry) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	g := c.grant
	if g == nil || g.Resource != e.config.URL {
		return "", errMCPAuth
	}
	a := e.config.Auth
	reg := g.Registration
	// Compatibility with grants from the manual-registration preview.
	if reg == (oauthRegistration{}) {
		reg = oauthRegistration{Issuer: a.Issuer, ClientID: a.ClientID}
	}
	if !config.ValidMCPIssuer(reg.Issuer) || !config.ValidMCPClientID(reg.ClientID) ||
		(a.Issuer != "" && reg.Issuer != a.Issuer) || (a.ClientID != "" && reg.ClientID != a.ClientID) ||
		!sameHTTPSOrigin(g.TokenURL, reg.Issuer) {
		return "", errMCPAuth
	}
	if g.Token.Valid() {
		return g.Token.AccessToken, nil
	}
	if g.Token.RefreshToken == "" || e.ctx.Err() != nil {
		return "", errMCPAuth
	}
	// x/oauth2 doesn't include the resource indicator on refresh.
	client := *e.manager.oauthClient
	base := client.Transport
	if base == nil {
		base = http.DefaultTransport
	}
	client.Transport = mcpRoundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != g.TokenURL || r.Method != "POST" {
			return nil, errOAuthToken
		}
		if err := r.ParseForm(); err != nil {
			return nil, err
		}
		r.Body.Close()
		r.PostForm.Set("resource", g.Resource)
		body := r.PostForm.Encode()
		r.Body = io.NopCloser(strings.NewReader(body))
		r.ContentLength = int64(len(body))
		r.GetBody = nil
		return base.RoundTrip(r)
	})
	cfg := oauth2.Config{ClientID: reg.ClientID, Endpoint: oauth2.Endpoint{TokenURL: g.TokenURL, AuthStyle: oauth2.AuthStyleInParams}}
	token, err := cfg.TokenSource(context.WithValue(ctx, oauth2.HTTPClient, &client), &g.Token).Token()
	if err != nil {
		var re *oauth2.RetrieveError
		if errors.As(err, &re) && re.ErrorCode == "invalid_grant" {
			c.grant = nil
			_ = c.vault.Delete(mcpService, c.key)
			return "", errMCPAuth
		}
		return "", errOAuthToken
	}
	if !token.Valid() || !strings.EqualFold(token.Type(), "Bearer") {
		return "", errOAuthToken
	}
	g.Token = *token
	c.saveGrant(e, g)
	return token.AccessToken, nil
}
