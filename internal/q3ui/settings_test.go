package q3ui

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/snowmerak/q/v3/internal/q3"
	"github.com/snowmerak/q/v3/pkg/app/config"
	"github.com/snowmerak/q/v3/pkg/llm/decisions"
	"github.com/snowmerak/q/v3/pkg/llm/gateway"
)

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	return l.Addr().(*net.TCPAddr).Port
}

func TestConfigureLive(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.Header.Get("Authorization"), "Bearer q3-") {
			t.Error("forwarded client key")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":[{"id":"test"}]}`)
	}))
	defer upstream.Close()
	s := fixture(t, nil)
	s.cfg = config.Default()
	s.cfg.Q3 = &config.Q3Config{IdleSeconds: 30}
	s.cfg.LLM.Providers = []gateway.ProviderConfig{{ID: "test", Enabled: true, Type: "openai-compatible", BaseURL: upstream.URL + "/v1", APIKey: "keep-private", Headers: map[string]string{"X-Auth": "private-header"}}}
	s.cfg.Decisions = decisions.Config{Providers: []decisions.ProviderConfig{{ID: "judge", Protocol: "openai", BaseURL: upstream.URL + "/v1"}}, DefaultModelID: "judge/test"}
	path := filepath.Join(s.dir, config.FileName)
	if err := config.Save(path, s.cfg); err != nil {
		t.Fatal(err)
	}
	var err error
	s.cfg, err = q3.LoadConfig(s.dir)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.startConfig(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = s.watcher.Close()
		s.mu.Lock()
		if s.inference != nil {
			_ = s.inference.Close()
			s.inference = nil
		}
		s.mu.Unlock()
		s.providers.close()
		s.retired.Wait()
	}()
	load := func() settings {
		b, _ := json.Marshal(run(t, s, request{Action: "settings"}))
		if strings.Contains(string(b), "private") || strings.Contains(string(b), "api_key_hashes") {
			t.Fatal("exposed credential")
		}
		var v settings
		if err := json.Unmarshal(b, &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	save := func(v settings) settings { return run(t, s, request{Action: "configure", Settings: &v}).(settings) }
	v := load()
	if v.LoomGC.Disabled || v.LoomGC.TriggerRatio != 0.8 || v.LoomGC.TargetRatio != 0.6 || v.LoomGC.GraceHours != 1 {
		t.Fatal(v.LoomGC)
	}
	badGC := v
	badGC.LoomGC.TargetRatio = badGC.LoomGC.TriggerRatio
	if _, err := s.candidate(&badGC); err == nil {
		t.Fatal("invalid collection target accepted")
	}
	v.LoomGC = config.LoomGCConfig{Disabled: true, TriggerRatio: 0.9, TargetRatio: 0.7, GraceHours: 24}
	v.Search.Theme = "dark"
	v.Roles.ChatModel = "test/test"
	v.Gateway.Enabled = true
	v.Gateway.Port = freePort(t)
	v.Generate = true
	v = save(v)
	if !v.Running || len(v.Keys) != 1 || v.IssuedKey == "" {
		t.Fatal("gateway offline")
	}
	if got := run(t, s, request{Action: "view"}).(view).Theme; got != "dark" {
		t.Fatalf("theme missing: %q", got)
	}
	stored, err := q3.LoadConfig(s.dir)
	if err != nil || stored.Storage.Blob.LoomGC != v.LoomGC {
		t.Fatal("GC settings not persisted", err)
	}
	if err != nil || stored.Q3.Theme != "dark" {
		t.Fatal("theme not persisted", err)
	}
	invalid := v
	invalid.Search.Theme = "invalid"
	if _, err := s.candidate(&invalid); err == nil {
		t.Fatal("invalid theme accepted")
	}
	key := v.IssuedKey
	check := func(address, path, key string, want int) {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+address+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+key)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		body, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != want {
			t.Fatalf("%s: %d %s", path, resp.StatusCode, body)
		}
	}
	addr := v.Gateway.Address()
	s.EnableTray(false)
	if !s.HideToTray() || !load().TrayAvailable {
		t.Fatal("tray unavailable")
	}
	check(addr, "/v1/models", "other", http.StatusUnauthorized)
	check(addr, "/v1/models", key, http.StatusOK)
	s.Foreground()
	check(addr, "/v1/decisions/models", key, http.StatusOK)
	catalog := run(t, s, request{Action: "catalog"}).(modelCatalog)
	if len(catalog.Models) == 0 || len(catalog.Judges) == 0 {
		t.Fatalf("missing models: %+v", catalog)
	}
	check(addr, "/v1/providers/test/chatgpt", key, http.StatusNotFound)
	stored, err = q3.LoadConfig(s.dir)
	if err != nil || stored.LLM.Providers[0].APIKey != "keep-private" || stored.LLM.Providers[0].Headers["X-Auth"] != "private-header" {
		t.Fatal("lost provider settings", err)
	}
	bytes, _ := os.ReadFile(path)
	if strings.Contains(string(bytes), key) {
		t.Fatal("stored raw gateway key")
	}
	busy, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = busy.Close() }()
	next := load()
	next.Gateway.Port = busy.Addr().(*net.TCPAddr).Port
	if _, err = s.handle(t.Context(), request{Action: "configure", Settings: &next}); err == nil {
		t.Fatal("accepted port conflict")
	}
	check(addr, "/v1/models", key, http.StatusOK)
	next = load()
	next.Remove = next.Keys
	next.Generate = true
	v = save(next)
	check(addr, "/v1/models", key, http.StatusUnauthorized)
	check(addr, "/v1/models", v.IssuedKey, http.StatusOK)
	next = load()
	next.Gateway.Port = freePort(t)
	v = save(next)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatal("old listener still bound", err)
	}
	_ = ln.Close()
	stored, err = q3.LoadConfig(s.dir)
	if err != nil {
		t.Fatal(err)
	}
	stored.Server.Gateway.Enabled = false
	stored.Q3.IdleSeconds = 99
	if err = config.Save(path, stored); err != nil {
		t.Fatal(err)
	}
	for current := load(); current.Running || current.Search.IdleSeconds != 99; current = load() {
		if s.ctx.Err() != nil {
			t.Fatal("watcher did not apply edit")
		}
		time.Sleep(30 * time.Millisecond)
	}
	if _, err = s.handle(t.Context(), request{Action: "configure", Settings: &v}); err == nil {
		t.Fatal("stale edit overwrote config")
	}
	if err = os.WriteFile(path, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	for load().ConfigError == "" {
		if s.ctx.Err() != nil {
			t.Fatal("missing validation error")
		}
		time.Sleep(30 * time.Millisecond)
	}
	if load().Search.IdleSeconds != 99 {
		t.Fatal("invalid config replaced working settings")
	}
}

func TestAutoSkillsDefaultAndOptOut(t *testing.T) {
	for _, tc := range []struct{ name, configJSON string }{
		{"new", ""},
		{"no Q3 section", `{"version":3}`},
		{"no auto_skills flag", `{"version":3,"q3":{"idle_seconds":0}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := fixture(t, nil)
			if tc.configJSON != "" {
				if err := os.WriteFile(filepath.Join(s.dir, config.FileName), []byte(tc.configJSON), 0600); err != nil {
					t.Fatal(err)
				}
			}
			var err error
			s.cfg, err = q3.LoadConfig(s.dir)
			if err != nil {
				t.Fatal(err)
			}
			if !s.settings().Search.AutoSkills {
				t.Fatal("auto_skills should default to on")
			}
			for _, want := range []bool{false, true} {
				v := s.settings()
				v.Search.AutoSkills = want
				run(t, s, request{Action: "configure", Settings: &v})
				s.cfg, err = q3.LoadConfig(s.dir)
				if err != nil {
					t.Fatal(err)
				}
				if got := s.settings().Search.AutoSkills; got != want {
					t.Fatalf("reloaded auto_skills = %t, want %t", got, want)
				}
			}
		})
	}
}

func TestACPSettings(t *testing.T) {
	s := fixture(t, nil)
	s.cfg = config.Default()
	s.cfg.Q3 = &config.Q3Config{}
	v := s.settings()
	v.Providers = []providerForm{{ID: "external", Type: "acp", ACPCommand: "sample", ACPArgs: []string{"acp", "--stdio"}, ACPCwd: t.TempDir(), ACPPolicy: "inherit", ACPModel: "small", ACPMode: "edit"}}
	v.Search.AutoSkills = true
	c, err := s.candidate(&v)
	if err != nil {
		t.Fatal(err)
	}
	s.cfg = c
	restored := s.settings()
	p := restored.Providers[0]
	if p.ACPCommand != "sample" || len(p.ACPArgs) != 2 || p.ACPMode != "edit" || p.ACPModel != "small" || p.ACPCwd != v.Providers[0].ACPCwd || !restored.Search.AutoSkills {
		t.Fatal(p)
	}
	restored.Providers[0].ACPPolicy = "allow"
	if _, err = s.candidate(&restored); err == nil {
		t.Fatal("unexpected permanent grant")
	}
}
