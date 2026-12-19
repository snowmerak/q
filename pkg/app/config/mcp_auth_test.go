package config

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestMCPAuthConfig(t *testing.T) {
	cfg := Default()
	cfg.Tools.MCPServers = []MCPServerConfig{{ID: "tools", Transport: "http", Enabled: true, URL: "https://tools.example/mcp"}}
	s := &cfg.Tools.MCPServers[0]
	for _, a := range []*MCPAuth{nil, {Type: "none"}, {Type: "bearer", Source: "keyring"}, {Type: "basic", UsernameEnv: "USER", PasswordEnv: "PASSWORD"}, {Type: "headers", HeadersEnv: map[string]string{"X-Key": "MY_KEY"}}, {Type: "oauth"}, {Type: "oauth", Issuer: "https://auth.example"}, {Type: "oauth", Issuer: "https://auth.example", ClientID: "public"}} {
		s.Auth = a
		data, err := json.Marshal(cfg)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Parse(data); err != nil {
			t.Fatalf("%+v: %v", a, err)
		}
	}
	for _, a := range []*MCPAuth{{Type: "bearer", TokenEnv: "$SECRET"}, {Type: "headers", HeaderNames: []string{"Authorization"}, Source: "keyring"}, {Type: "headers", HeadersEnv: map[string]string{"Mcp-Session-Id": "API_KEY"}}, {Type: "headers", Source: "keyring", HeaderNames: []string{"x-key", "X_Key"}}, {Type: "basic", UsernameEnv: "USER"}, {Type: "oauth", Issuer: "http://auth.example", ClientID: "client"}, {Type: "oauth", ClientID: "   "}, {Type: "oauth", Issuer: "https://auth.example?token=x"}, {Type: "none", TokenEnv: "BAD"}} {
		s.Auth = a
		if cfg.Validate() == nil {
			t.Errorf("accepted %+v", a)
		}
	}
	s.Auth = &MCPAuth{Type: "bearer", Source: "keyring"}
	for _, endpoint := range []string{"http://public.example", "https://user@public.example", "https://public.example?token=x", "https://public.example#fragment"} {
		s.URL = endpoint
		if cfg.Validate() == nil {
			t.Errorf("accepted %v", endpoint)
		}
	}
	s.Transport = "stdio"
	s.Command = "tools"
	if cfg.Validate() == nil {
		t.Error("accepted HTTP auth for stdio")
	}
}

func TestMCPRedactedEnv(t *testing.T) {
	cfg := Default()
	cfg.Tools.MCPServers = []MCPServerConfig{{ID: "tools", Transport: "stdio", Command: "server", Env: map[string]string{"KEY": "secret-value", "REF": "${ENV_REF}", "DEL": "secret-value"}}}
	redacted := cfg.Redact()
	data, _ := json.Marshal(redacted)
	if strings.Contains(string(data), "secret-value") || redacted.Tools.MCPServers[0].Env["REF"] != "${ENV_REF}" {
		t.Fatal("redaction failed")
	}
	delete(redacted.Tools.MCPServers[0].Env, "DEL")
	if err := redacted.RestoreMCPEnv(cfg); err != nil {
		t.Fatal(err)
	}
	if redacted.Tools.MCPServers[0].Env["KEY"] != "secret-value" || len(redacted.Tools.MCPServers[0].Env) != 2 || len(cfg.Tools.MCPServers[0].Env) != 3 {
		t.Fatal("bad merge")
	}
	stale := cfg.Redact()
	stale.Tools.MCPServers[0].Args = []string{"different"}
	if stale.RestoreMCPEnv(cfg) == nil {
		t.Fatal("masked values moved to changed process")
	}
}
