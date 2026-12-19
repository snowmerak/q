package config

import (
	"errors"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// MCPAuth describes where to find credentials. Secret values never belong here.
type MCPAuth struct {
	Type        string            `json:"type"`
	Source      string            `json:"source,omitempty"`
	TokenEnv    string            `json:"token_env,omitempty"`
	UsernameEnv string            `json:"username_env,omitempty"`
	PasswordEnv string            `json:"password_env,omitempty"`
	HeadersEnv  map[string]string `json:"headers_env,omitempty"`
	HeaderNames []string          `json:"header_names,omitempty"`
	Issuer      string            `json:"issuer,omitempty"`
	ClientID    string            `json:"client_id,omitempty"`
}

var envName = regexp.MustCompile("^[A-Za-z_][A-Za-z0-9_]*$")
var headerName = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9_-]*$")
var envReference = regexp.MustCompile("^\\$(?:[A-Za-z_][A-Za-z0-9_]*|\\{[A-Za-z_][A-Za-z0-9_]*\\})$")

func (s MCPServerConfig) AuthType() string {
	if s.Auth == nil {
		return "none"
	}
	return s.Auth.Type
}

func (s MCPServerConfig) ValidateAuth() error {
	a := s.Auth
	if a == nil {
		return nil
	}
	if s.Transport != "http" {
		return errors.New("authentication requires HTTP transport")
	}
	u, err := url.Parse(s.URL)
	if a.Type != "none" {
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" || u.RawQuery != "" {
			return errors.New("authenticated MCP requires an HTTPS endpoint without credentials, query or fragment")
		}
	}
	keyring := a.Source == "keyring"
	if a.Source != "" && a.Source != "env" && !keyring {
		return errors.New("invalid credential source")
	}
	valid := func(name string) bool {
		if keyring {
			return name == ""
		}
		return envName.MatchString(name)
	}
	if a.Type != "bearer" && a.TokenEnv != "" || a.Type != "basic" && (a.UsernameEnv != "" || a.PasswordEnv != "") ||
		a.Type != "headers" && (len(a.HeadersEnv) != 0 || len(a.HeaderNames) != 0) ||
		a.Type != "oauth" && (a.Issuer != "" || a.ClientID != "") ||
		(a.Type == "oauth" || a.Type == "none") && a.Source != "" {
		return errors.New("fields do not match the selected authentication method")
	}
	switch a.Type {
	case "none":
	case "bearer":
		if !valid(a.TokenEnv) {
			return errors.New("invalid bearer token reference")
		}
	case "basic":
		if !valid(a.UsernameEnv) || !valid(a.PasswordEnv) {
			return errors.New("invalid Basic credential references")
		}
	case "headers":
		names := a.HeaderNames
		if keyring && len(a.HeadersEnv) != 0 || !keyring && len(names) != 0 {
			return errors.New("use only the selected header source")
		}
		if !keyring {
			for name, ref := range a.HeadersEnv {
				if !envName.MatchString(ref) {
					return errors.New("invalid header environment reference")
				}
				names = append(names, name)
			}
		}
		if len(names) == 0 || len(names) > 32 {
			return errors.New("provide 1 to 32 API headers")
		}
		seen := map[string]bool{}
		for _, name := range names {
			k := http.CanonicalHeaderKey(strings.ReplaceAll(name, "_", "-"))
			if !headerName.MatchString(name) || seen[k] || strings.HasPrefix(k, "Mcp-") || strings.HasPrefix(k, "Proxy-") || strings.HasPrefix(k, "Content-") || strings.HasPrefix(k, "Sec-") || strings.HasPrefix(k, "X-Forwarded-") {
				return errors.New("invalid, reserved or duplicate header name")
			}
			switch k {
			case "Authorization", "Cookie", "Host", "Connection", "Accept", "Origin", "Last-Event-Id", "Transfer-Encoding", "Upgrade", "Trailer", "Te", "Expect", "Forwarded", "Referer", "Accept-Encoding", "User-Agent":
				return errors.New("reserved HTTP header")
			}
			seen[k] = true
		}
	case "oauth":
		if a.Issuer != "" && !ValidMCPIssuer(a.Issuer) {
			return errors.New("OAuth issuer must be an HTTPS URL without credentials, query or fragment")
		}
		if a.ClientID != "" && !ValidMCPClientID(a.ClientID) {
			return errors.New("invalid OAuth client ID")
		}
	default:
		return errors.New("unsupported MCP authentication type")
	}
	return nil
}

func ValidMCPIssuer(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && len(raw) <= 2048 && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && !strings.ContainsAny(raw, "?#\\ \t\r\n")
}

func ValidMCPClientID(id string) bool {
	return id != "" && len(id) <= 1024 && strings.TrimSpace(id) == id && !strings.ContainsFunc(id, func(r rune) bool { return r < 32 || r == 127 })
}

const maskedMCPValue = "••••••••"

func redactMCP(servers []MCPServerConfig) []MCPServerConfig {
	out := slices.Clone(servers)
	for i, s := range out {
		out[i].Env = maps.Clone(s.Env)
		for k, v := range s.Env {
			if v != "" && !envReference.MatchString(v) {
				out[i].Env[k] = maskedMCPValue
			}
		}
	}
	return out
}

// Restore only redacted values on the same process definition. An absent
// key is a deletion. A stale form cannot move a secret to another command.
func (c *Config) RestoreMCPEnv(prev Config) error {
	for i, s := range c.Tools.MCPServers {
		for key, value := range s.Env {
			if value != maskedMCPValue {
				continue
			}
			found := false
			for _, old := range prev.Tools.MCPServers {
				if old.ID == s.ID && old.Transport == s.Transport && old.Command == s.Command && slices.Equal(old.Args, s.Args) && old.Env[key] != "" {
					c.Tools.MCPServers[i].Env[key] = old.Env[key]
					found = true
					break
				}
			}
			if !found {
				return errors.New("remove or replace masked environment values before changing the MCP command or ID")
			}
		}
	}
	return nil
}
