package q3ui

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"path/filepath"
	"slices"
	"strings"

	"github.com/snowmerak/q/v3/internal/q3"
	"github.com/snowmerak/q/v3/pkg/app/config"
	"github.com/snowmerak/q/v3/pkg/llm/decisions"
	"github.com/snowmerak/q/v3/pkg/llm/gateway"
)

// Allowlist editable fields. Never send stored credentials, request headers,
// arbitrary provider bodies or ACP environments to the renderer.
type providerForm struct {
	ACPCommand, ACPCwd, ACPMode, ACPPolicy, ACPModel      string
	ACPArgs                                               []string
	Original, ID, Prefix, Type, Kind, URL, KeyEnv, Filter string
	Enabled                                               bool
	Models                                                []string
}
type settings struct {
	TrayAvailable                           bool
	StartAtLogin                            *bool  `json:",omitempty"`
	SetStartAtLogin                         *bool  `json:",omitempty"`
	LoginError                              string `json:",omitempty"`
	Revision                                uint64
	MCP                                     []config.MCPServerConfig
	LoomMaxArtifactBytes, LoomMaxStoreBytes int64
	Roles                                   config.LLMRolesConfig
	Providers                               []providerForm
	Decisions                               decisions.Config
	Embedding                               config.EmbeddingsConfig
	Search                                  config.Q3Config
	BrowserEnabled                          bool
	BrowserDriver                           string
	Gateway                                 config.GatewayServerConfig
	Keys, Remove                            []string
	Generate                                bool
	IssuedKey                               string `json:",omitempty"`
	Running                                 bool
	ConfigError, ListenError                string
	Overrides                               []string
}

func (s *Server) settings() settings {
	c := s.cfg
	v := settings{
		TrayAvailable: s.desktop.tray,
		MCP:           c.Redact().Tools.MCPServers, LoomMaxArtifactBytes: c.Storage.Blob.LoomMaxArtifactBytes, LoomMaxStoreBytes: c.Storage.Blob.LoomMaxStoreBytes,
		Revision: s.revision, Roles: c.LLM.Roles, Providers: []providerForm{}, Decisions: c.Decisions, Embedding: c.Embeddings,
		Search: *c.Q3, Gateway: c.Server.Gateway, Running: s.inference != nil, Keys: []string{},
		BrowserEnabled: c.Tools.BrowserControl.Enabled, BrowserDriver: c.Tools.BrowserControl.Preferred,
		ConfigError: s.configError, ListenError: s.listenError,
	}
	if login := s.desktop.login; login != nil {
		if enabled, err := login.enabled(); err != nil {
			v.LoginError = "Windows 자동 시작 설정을 읽을 수 없습니다. " + err.Error()
		} else {
			v.StartAtLogin = &enabled
		}
	}
	v.Gateway.APIKeyHashes = nil
	for _, h := range c.Server.Gateway.APIKeyHashes {
		v.Keys = append(v.Keys, h[:12])
	}
	for _, p := range c.LLM.Providers {
		v.Providers = append(v.Providers, providerForm{
			ACPCommand: p.ACP.Command, ACPCwd: p.ACP.WorkingDirectory, ACPMode: p.ACP.Mode, ACPPolicy: p.ACP.PermissionPolicy, ACPModel: p.ACP.Model, ACPArgs: p.ACP.Args,
			Original: p.ID, ID: p.ID, Prefix: p.Prefix, Type: p.Type, Kind: p.Kind, URL: p.BaseURL, KeyEnv: p.APIKeyEnv, Filter: p.ModelFilterRegex, Enabled: p.Enabled, Models: p.Models,
		})
	}
	if q3.SearchSettings(c) != v.Search {
		v.Overrides = append(v.Overrides, "검색 서버 환경 변수")
	}
	return v
}

func (s *Server) candidate(v *settings) (config.Config, error) {
	c := s.cfg
	if v == nil || v.Revision != s.revision {
		return c, errors.New("환경 설정이 변경되었습니다. 다시 불러오세요")
	}
	if v.Providers == nil {
		return c, errors.New("공급자 목록이 누락되었습니다")
	}
	if v.MCP != nil {
		c.Tools.MCPServers = v.MCP
		if err := c.RestoreMCPEnv(s.cfg); err != nil {
			return c, err
		}
	}
	c.Storage.Blob.LoomMaxArtifactBytes = v.LoomMaxArtifactBytes
	c.Storage.Blob.LoomMaxStoreBytes = v.LoomMaxStoreBytes
	c.Q3 = &v.Search
	c.Decisions, c.Embeddings = v.Decisions, v.Embedding
	c.Tools.BrowserControl.Enabled = v.BrowserEnabled
	c.Tools.BrowserControl.Preferred = v.BrowserDriver
	c.LLM.Roles = v.Roles
	current := map[string]gateway.ProviderConfig{}
	for _, p := range c.LLM.Providers {
		current[p.ID] = p
	}
	c.LLM.Providers = []gateway.ProviderConfig{}
	for _, form := range v.Providers {
		p := current[form.Original]
		if form.Original != "" && p.ID == "" {
			return c, errors.New("원본 공급자 ID가 올바르지 않습니다")
		}
		delete(current, form.Original)
		p.ID, p.Type, p.Kind, p.Enabled = form.ID, form.Type, form.Kind, form.Enabled
		p.Prefix, p.BaseURL, p.ModelFilterRegex = strings.TrimSpace(form.Prefix), strings.TrimSpace(form.URL), form.Filter
		if form.Type == "acp" {
			if form.ACPPolicy == "allow" && p.ACP.PermissionPolicy != "allow" {
				return c, errors.New("자동 허용 대신 호출별 승인을 선택하세요")
			}
			if p.ACP.Command != strings.TrimSpace(form.ACPCommand) {
				p.ACP.Environment = nil
			}
			p.ACP.Command = strings.TrimSpace(form.ACPCommand)
			p.ACP.Args = form.ACPArgs
			p.ACP.WorkingDirectory = strings.TrimSpace(form.ACPCwd)
			p.ACP.Model = strings.TrimSpace(form.ACPModel)
			p.ACP.Mode = strings.TrimSpace(form.ACPMode)
			p.ACP.PermissionPolicy = form.ACPPolicy
			p.BaseURL, p.APIKey, p.APIKeyEnv = "", "", ""
		} else {
			p.ACP = gateway.ACPConfig{}
		}
		p.Models = nil
		for _, id := range form.Models {
			if id = strings.TrimSpace(id); id != "" {
				p.Models = append(p.Models, id)
			}
		}
		if form.Type != "acp" && p.APIKeyEnv != form.KeyEnv {
			p.APIKey = ""
		}
		p.APIKeyEnv = form.KeyEnv
		c.LLM.Providers = append(c.LLM.Providers, p)
	}
	c.Server.Gateway = v.Gateway
	c.Server.Gateway.APIKeyHashes = nil
	for _, h := range s.cfg.Server.Gateway.APIKeyHashes {
		if !slices.Contains(v.Remove, h[:12]) {
			c.Server.Gateway.APIKeyHashes = append(c.Server.Gateway.APIKeyHashes, h)
		}
	}
	if v.Generate {
		var raw [32]byte
		if _, err := rand.Read(raw[:]); err != nil {
			return c, err
		}
		v.IssuedKey = "q3-" + hex.EncodeToString(raw[:])
		c.Server.Gateway.APIKeyHashes = append(c.Server.Gateway.APIKeyHashes, fmt.Sprintf("%x", sha256.Sum256([]byte(v.IssuedKey))))
	}
	return c, q3.ValidateConfig(c)
}

func same(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

func (s *Server) saveSettings(v *settings) (settings, error) {
	// An external edit may race the file watcher's debounce period.
	s.reloadLocked()
	if s.configError != "" {
		return settings{}, errors.New(s.configError)
	}
	next, err := s.candidate(v)
	if err != nil {
		return settings{}, err
	}
	ln, err := s.bind(next.Server.Gateway)
	if err != nil {
		return settings{}, fmt.Errorf("게이트웨이 주소를 열 수 없습니다. %w", err)
	}
	var undo func() error
	if v.SetStartAtLogin != nil {
		if s.desktop.login == nil {
			err = errors.New("Windows 데스크톱에서만 자동 시작을 설정할 수 있습니다")
		} else if undo, err = s.desktop.login.set(*v.SetStartAtLogin); err != nil {
			err = fmt.Errorf("Windows 자동 시작 설정을 변경할 수 없습니다. %w", err)
		}
	}
	if err == nil {
		err = config.Save(filepath.Join(s.dir, config.FileName), next)
	}
	if err != nil {
		if ln != nil {
			_ = ln.Close()
		}
		if undo != nil {
			err = errors.Join(err, undo())
		}
		return settings{}, err
	}
	s.applyLocked(next, ln, nil)
	result := s.settings()
	if v.Generate {
		result.IssuedKey = v.IssuedKey
	}
	return result, nil
}

func (s *Server) startConfig() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.providers = &providers{}
	s.revision = 1
	refresh := func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.ctx.Err() == nil {
			s.reloadLocked()
		}
	}
	w, err := config.StartWatcher(s.ctx, filepath.Join(s.dir, config.FileName), s.cfg,
		func(_, _ config.Config) { refresh() }, func(error) { refresh() })
	if err != nil {
		return err
	}
	s.watcher = w
	s.configureMCPLocked(s.cfg.Tools.MCPServers, false)
	ln, err := s.bind(s.cfg.Server.Gateway)
	if err != nil {
		s.listenError = err.Error()
	}
	s.listenLocked(ln)
	return nil
}

func (s *Server) reloadLocked() {
	if s.active != nil {
		s.pendingReload = true
		return
	}
	s.pendingReload = false
	next, err := q3.LoadConfig(s.dir)
	if err != nil {
		s.configError = err.Error()
		return
	}
	s.configError = ""
	if same(next, s.cfg) {
		return
	}
	ln, err := s.bind(next.Server.Gateway)
	s.applyLocked(next, ln, err)
}

// Publish between turns, with the listener and its authorization snapshot
// changed under the same lock. Retire old providers after in-flight requests.
func (s *Server) applyLocked(next config.Config, ln net.Listener, bindErr error) {
	if !same(s.cfg.GatewayConfig(), next.GatewayConfig()) {
		old := s.providers
		s.providers = &providers{}
		s.retired.Go(old.close)
	}
	oldSearch, newSearch := q3.SearchSettings(s.cfg), q3.SearchSettings(next)
	// Presentation and turn preferences do not affect the search connection.
	oldSearch.QuitOnClose = newSearch.QuitOnClose
	oldSearch.Theme, oldSearch.IdleSeconds, oldSearch.AutoSkills = newSearch.Theme, newSearch.IdleSeconds, newSearch.AutoSkills
	if !same(s.cfg.Embeddings, next.Embeddings) || !same(s.cfg.Decisions, next.Decisions) || !same(s.cfg.LLM.Providers, next.LLM.Providers) || oldSearch != newSearch {
		s.library.Close()
		s.library = nil
	}
	if !same(s.cfg.Tools.MCPServers, next.Tools.MCPServers) {
		s.mcpError = ""
		s.configureMCPLocked(next.Tools.MCPServers, false)
	}
	s.cfg = next
	s.scheduleBackgroundLocked()
	s.revision++
	s.listenError = ""
	if bindErr != nil {
		s.listenError = bindErr.Error()
	}
	s.listenLocked(ln)
}
