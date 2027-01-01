// Package config handles Q3 settings, validation, redaction, and hot reload.
package config

import (
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"

	"github.com/snowmerak/q/v3/internal/fsutil"
	"github.com/snowmerak/q/v3/pkg/llm/decisions"
	"github.com/snowmerak/q/v3/pkg/llm/gateway"
)

const (
	Version  = 3
	FileName = "config.json"
)

type Config struct {
	Q3         *Q3Config        `json:"q3,omitempty"`
	Version    int              `json:"version"`
	Server     ServerConfig     `json:"server"`
	Storage    StorageConfig    `json:"storage"`
	LLM        LLMConfig        `json:"llm"`
	Decisions  decisions.Config `json:"decisions"`
	Embeddings EmbeddingsConfig `json:"embeddings"`
	Tools      ToolsConfig      `json:"tools"`
}

type Q3Config struct {
	ToolApproval string `json:"tool_approval,omitempty"`
	QuitOnClose  bool   `json:"quit_on_close,omitempty"`
	Theme        string `json:"theme,omitempty"`
	AutoSkills   bool   `json:"auto_skills"`
	IdleSeconds  int    `json:"idle_seconds"`
	Driver       string `json:"driver,omitempty"`
	URL          string `json:"url,omitempty"`
	Index        string `json:"index,omitempty"`
	TokenEnv     string `json:"token_env,omitempty"`
	GaruDir      string `json:"garu_dir,omitempty"`
}

type ServerConfig struct {
	Gateway GatewayServerConfig `json:"gateway"`
}

// GatewayServerConfig controls inbound OpenAI-compatible requests. Only
// SHA-256 digests of randomly generated client keys are persisted.
type GatewayServerConfig struct {
	Enabled      bool     `json:"enabled"`
	ListenIP     string   `json:"listen_ip"`
	Port         int      `json:"port"`
	NoAuth       bool     `json:"no_auth"`
	APIKeyHashes []string `json:"api_key_hashes,omitempty"`
}

func (g GatewayServerConfig) Address() string {
	return net.JoinHostPort(g.ListenIP, strconv.Itoa(g.Port))
}

func (g GatewayServerConfig) Validate() error {
	if net.ParseIP(g.ListenIP) == nil || g.Port < 1 || g.Port > 65535 {
		return errors.New("config: server.gateway requires a valid listen_ip and port (1–65535)")
	}
	if g.Enabled && !g.NoAuth && len(g.APIKeyHashes) == 0 {
		return errors.New("config: server.gateway requires an API key unless no_auth is explicitly enabled")
	}
	for _, hash := range g.APIKeyHashes {
		if b, err := hex.DecodeString(hash); err != nil || len(b) != sha256.Size || hash != strings.ToLower(hash) {
			return errors.New("config: server.gateway.api_key_hashes must contain lowercase hex SHA-256 digests")
		}
	}
	return nil
}

type StorageConfig struct {
	Blob BlobConfig `json:"blob"`
}

type BlobConfig struct {
	LoomGC               LoomGCConfig `json:"loom_gc"`
	LoomMaxArtifactBytes int64        `json:"loom_max_artifact_bytes,omitempty"`
	LoomMaxStoreBytes    int64        `json:"loom_max_store_bytes,omitempty"`
}

type LoomGCConfig struct {
	Disabled     bool    `json:"disabled"`
	TriggerRatio float64 `json:"trigger_ratio"`
	TargetRatio  float64 `json:"target_ratio"`
	GraceHours   int     `json:"grace_hours"`
}

type LLMConfig struct {
	ModelGroups               map[string]gateway.ModelGroupConfig `json:"model_groups,omitempty"`
	ModelCacheRefreshInterval string                              `json:"model_cache_refresh_interval,omitempty"`
	ModelCacheRefreshTimeout  string                              `json:"model_cache_refresh_timeout,omitempty"`
	Providers                 []gateway.ProviderConfig            `json:"providers"`
	Roles                     LLMRolesConfig                      `json:"roles"`
	ModelBehaviors            map[string]gateway.ModelBehavior    `json:"model_behaviors,omitempty"`
}

type LLMRolesConfig struct {
	ChatModel             string `json:"chat_model,omitempty"`
	ChatReasoningEffort   string `json:"chat_reasoning_effort,omitempty"`
	MemoryModel           string `json:"memory_model,omitempty"`
	MemoryReasoningEffort string `json:"memory_reasoning_effort,omitempty"`
}

type EmbeddingsConfig struct {
	Enabled        bool   `json:"enabled"`
	ProviderID     string `json:"provider_id,omitempty"`
	BaseURL        string `json:"base_url,omitempty"`
	APIKeyEnv      string `json:"api_key_env,omitempty"`
	Model          string `json:"model,omitempty"`
	Revision       string `json:"revision,omitempty"`
	Dimensions     int    `json:"dimensions,omitempty"`
	QueryPrefix    string `json:"query_prefix,omitempty"`
	DocumentPrefix string `json:"document_prefix,omitempty"`
	TimeoutMS      int    `json:"timeout_ms,omitempty"`
}

type ToolsConfig struct {
	BrowserControl BrowserControlConfig `json:"browser_control"`
	MCPServers     []MCPServerConfig    `json:"mcp_servers,omitempty"`
}

type BrowserControlConfig struct {
	Enabled   bool                           `json:"enabled"`
	Preferred string                         `json:"preferred"` // "cdp-q-driver" | "ego-browser"
	Drivers   map[string]BrowserDriverConfig `json:"drivers,omitempty"`
}

type BrowserDriverConfig struct {
	Command string   `json:"command,omitempty"`
	Args    []string `json:"args,omitempty"`
}

type MCPServerConfig struct {
	Auth      *MCPAuth          `json:"auth,omitempty"`
	ID        string            `json:"id"`
	Transport string            `json:"transport"` // "stdio" | "http"
	Enabled   bool              `json:"enabled"`
	Command   string            `json:"command,omitempty"`
	Args      []string          `json:"args,omitempty"`
	Env       map[string]string `json:"env,omitempty"`
	URL       string            `json:"url,omitempty"`
}

// Default returns a local-first single-instance configuration ready to run.
func Default() Config {
	return Config{
		Version: Version,
		Server: ServerConfig{
			Gateway: GatewayServerConfig{ListenIP: "127.0.0.1", Port: 17372},
		},
		Storage: StorageConfig{
			Blob: BlobConfig{
				LoomGC:               LoomGCConfig{TriggerRatio: 0.8, TargetRatio: 0.6, GraceHours: 1},
				LoomMaxArtifactBytes: 64 << 20,
				LoomMaxStoreBytes:    256 << 20,
			},
		},
		LLM: LLMConfig{
			ModelCacheRefreshInterval: "15m",
			ModelCacheRefreshTimeout:  "10s",
			Providers:                 []gateway.ProviderConfig{},
		},
		Decisions: decisions.Config{
			Providers: []decisions.ProviderConfig{},
			Models:    []decisions.ModelConfig{},
		},
		Embeddings: EmbeddingsConfig{
			Enabled:   false,
			TimeoutMS: 15000,
		},
		Tools: ToolsConfig{
			BrowserControl: BrowserControlConfig{
				Enabled:   true,
				Preferred: "cdp-q-driver",
				Drivers: map[string]BrowserDriverConfig{
					"cdp-q-driver": {Args: []string{"cdp"}},
					"ego-browser":  {Command: "ego-browser"},
				},
			},
			MCPServers: []MCPServerConfig{},
		},
	}
}

// Load reads and strictly validates path. When path does not exist, Default()
// is returned without creating the file.
func Load(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Default(), nil
		}
		return Config{}, fmt.Errorf("read config %s: %w", path, err)
	}
	return Parse(data)
}

// Parse strictly decodes and validates JSON config bytes.
func Parse(data []byte) (Config, error) {
	// Early Q3 previews wrote a wider schema. Only accept that shape when
	// the file explicitly belongs to Q3. Never discover or load work sessions.
	var header struct {
		Version int              `json:"version"`
		Q3      *json.RawMessage `json:"q3"`
	}
	if err := json.Unmarshal(data, &header); err != nil {
		return Config{}, fmt.Errorf("decode config: %w", err)
	}
	var cfg Config
	if header.Q3 != nil {
		// Decode over the default so an explicit false survives save and reload.
		cfg.Q3 = &Q3Config{AutoSkills: true}
	}
	dec := json.NewDecoder(bytes.NewReader(data))

	preview := header.Version == 2 && header.Q3 != nil
	if !preview {
		dec.DisallowUnknownFields()
	}
	if err := dec.Decode(&cfg); err != nil {
		return Config{}, fmt.Errorf("decode config: %w", err)
	}

	if preview {
		cfg.Version = Version
	}
	cfg = cfg.withDefaults()
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// Save atomically writes cfg as formatted JSON after validation.
func Save(path string, cfg Config) error {
	cfg = cfg.withDefaults()
	if err := cfg.Validate(); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal config: %w", err)
	}
	data = append(data, '\n')
	return fsutil.WriteFileAtomic(path, data, 0o600)
}

func (c Config) withDefaults() Config {
	def := Default()
	if c.Version == 0 {
		c.Version = def.Version
	}
	c.Server.Gateway.ListenIP = strings.TrimSpace(c.Server.Gateway.ListenIP)
	if c.Server.Gateway.ListenIP == "" {
		c.Server.Gateway.ListenIP = def.Server.Gateway.ListenIP
	}
	if c.Server.Gateway.Port == 0 {
		c.Server.Gateway.Port = def.Server.Gateway.Port
	}
	if c.Storage.Blob.LoomMaxArtifactBytes == 0 {
		c.Storage.Blob.LoomMaxArtifactBytes = def.Storage.Blob.LoomMaxArtifactBytes
	}
	if c.Storage.Blob.LoomMaxStoreBytes == 0 {
		c.Storage.Blob.LoomMaxStoreBytes = def.Storage.Blob.LoomMaxStoreBytes
	}
	gc := &c.Storage.Blob.LoomGC
	if gc.TriggerRatio == 0 {
		gc.TriggerRatio = def.Storage.Blob.LoomGC.TriggerRatio
	}
	if gc.TargetRatio == 0 {
		gc.TargetRatio = def.Storage.Blob.LoomGC.TargetRatio
	}
	if gc.GraceHours == 0 {
		gc.GraceHours = def.Storage.Blob.LoomGC.GraceHours
	}
	if strings.TrimSpace(c.LLM.ModelCacheRefreshInterval) == "" {
		c.LLM.ModelCacheRefreshInterval = def.LLM.ModelCacheRefreshInterval
	}
	if strings.TrimSpace(c.LLM.ModelCacheRefreshTimeout) == "" {
		c.LLM.ModelCacheRefreshTimeout = def.LLM.ModelCacheRefreshTimeout
	}
	if c.Embeddings.TimeoutMS == 0 {
		c.Embeddings.TimeoutMS = def.Embeddings.TimeoutMS
	}
	if strings.TrimSpace(c.Tools.BrowserControl.Preferred) == "" {
		c.Tools.BrowserControl.Preferred = def.Tools.BrowserControl.Preferred
	}
	return c
}

// Validate checks schema invariants without probing external hosts.
func (c Config) Validate() error {
	if c.Version != Version {
		return fmt.Errorf("config: unsupported version %d (want %d)", c.Version, Version)
	}
	g := c.Server.Gateway
	if err := g.Validate(); err != nil {
		return err
	}
	if c.Storage.Blob.LoomMaxArtifactBytes < 1 || c.Storage.Blob.LoomMaxArtifactBytes > 1024<<20 {
		return errors.New("config: storage.blob.loom_max_artifact_bytes must be between 1 and 1073741824")
	}
	if c.Storage.Blob.LoomMaxStoreBytes < 1 || c.Storage.Blob.LoomMaxStoreBytes > 10240<<20 {
		return errors.New("config: storage.blob.loom_max_store_bytes must be between 1 and 10737418240")
	}
	if c.Storage.Blob.LoomMaxArtifactBytes > c.Storage.Blob.LoomMaxStoreBytes {
		return errors.New("config: storage.blob.loom_max_artifact_bytes cannot exceed loom_max_store_bytes")
	}
	gc := c.Storage.Blob.LoomGC
	if !(gc.TargetRatio > 0 && gc.TargetRatio < gc.TriggerRatio && gc.TriggerRatio < 1) {
		return errors.New("목표 사용률은 0%보다 크고 시작 사용률보다 낮아야 하며, 시작 사용률은 100% 미만이어야 합니다")
	}
	if gc.GraceHours < 1 || gc.GraceHours > 24*365 {
		return errors.New("자료 보호 시간은 1~8760시간으로 지정하세요")
	}
	if err := c.Decisions.Validate(); err != nil {
		return fmt.Errorf("config: decisions: %w", err)
	}
	if c.Embeddings.Enabled {
		if strings.TrimSpace(c.Embeddings.Model) == "" || c.Embeddings.Dimensions < 1 {
			return errors.New("config: enabled embeddings require model and positive dimensions")
		}
		if pid := strings.TrimSpace(c.Embeddings.ProviderID); pid != "" {
			var found *gateway.ProviderConfig
			for i := range c.LLM.Providers {
				if strings.TrimSpace(c.LLM.Providers[i].ID) == pid {
					found = &c.LLM.Providers[i]
					break
				}
			}
			if found == nil {
				return fmt.Errorf("config: embeddings provider_id %q not found in llm.providers", pid)
			}
			switch found.Type {
			case "openai-compatible", "openrouter", "grok", "xai":
			default:
				return fmt.Errorf("config: embeddings provider_id %q type %q does not support embeddings", pid, found.Type)
			}
		} else if strings.TrimSpace(c.Embeddings.BaseURL) == "" {
			return errors.New("config: enabled embeddings require provider_id or base_url")
		}
	}
	switch c.Tools.BrowserControl.Preferred {
	case "cdp-q-driver", "ego-browser":
	default:
		return fmt.Errorf("config: invalid tools.browser_control.preferred %q", c.Tools.BrowserControl.Preferred)
	}
	seenMCP := make(map[string]struct{}, len(c.Tools.MCPServers))
	for _, srv := range c.Tools.MCPServers {
		id := strings.TrimSpace(srv.ID)
		if id == "" {
			return errors.New("config: mcp_servers entry requires id")
		}
		if _, dup := seenMCP[id]; dup {
			return fmt.Errorf("config: duplicate mcp_servers id %q", id)
		}
		seenMCP[id] = struct{}{}
		if err := srv.ValidateAuth(); err != nil {
			return fmt.Errorf("config: mcp_servers %q: %w", id, err)
		}
		switch srv.Transport {
		case "stdio":
			if srv.Enabled && strings.TrimSpace(srv.Command) == "" {
				return fmt.Errorf("config: mcp_servers %q stdio transport requires command", id)
			}
		case "http":
			if srv.Enabled && strings.TrimSpace(srv.URL) == "" {
				return fmt.Errorf("config: mcp_servers %q http transport requires url", id)
			}
		default:
			return fmt.Errorf("config: mcp_servers %q unsupported transport %q", id, srv.Transport)
		}
	}
	for role, effort := range map[string]string{
		"chat_reasoning_effort":   c.LLM.Roles.ChatReasoningEffort,
		"memory_reasoning_effort": c.LLM.Roles.MemoryReasoningEffort,
	} {
		if effort != strings.TrimSpace(effort) {
			return fmt.Errorf("config: llm.roles.%s must not have surrounding whitespace", role)
		}
	}
	if err := gateway.ValidateModelGroups(c.LLMGatewayConfig()); err != nil {
		return fmt.Errorf("config: llm: %w", err)
	}
	if err := gateway.ValidateModelBehaviors(c.LLM.ModelBehaviors); err != nil {
		return fmt.Errorf("config: llm: %w", err)
	}
	return nil
}

// GatewayConfig includes both catalogs for standalone inference.
func (c Config) GatewayConfig() gateway.Config {
	result := c.LLMGatewayConfig()
	result.Decisions = c.Decisions
	return result
}

// LLMGatewayConfig is used by the app, which manages Decisions separately.
func (c Config) LLMGatewayConfig() gateway.Config {
	var behaviors map[string]gateway.ModelBehavior
	if len(c.LLM.ModelBehaviors) > 0 {
		behaviors = make(map[string]gateway.ModelBehavior, len(c.LLM.ModelBehaviors))
		for k, v := range c.LLM.ModelBehaviors {
			if v.Sampling != nil {
				s := *v.Sampling
				v.Sampling = &s
			}
			behaviors[k] = v
		}
	}
	return gateway.Config{
		ModelCacheRefreshInterval: c.LLM.ModelCacheRefreshInterval,
		ModelCacheRefreshTimeout:  c.LLM.ModelCacheRefreshTimeout,
		Providers:                 append([]gateway.ProviderConfig(nil), c.LLM.Providers...),
		ModelBehaviors:            behaviors,
		ModelGroups:               c.LLM.ModelGroups,
	}
}

// Redact returns a copy of c stripped of any inline secret values.
func (c Config) Redact() Config {
	out := c
	out.Tools.MCPServers = redactMCP(c.Tools.MCPServers)
	if len(c.LLM.Providers) > 0 {
		out.LLM.Providers = make([]gateway.ProviderConfig, len(c.LLM.Providers))
		for i, p := range c.LLM.Providers {
			p.APIKey = ""
			p.Codex.ConversationCache.Redis.Password = ""
			out.LLM.Providers[i] = p
		}
	}
	return out
}

// Authorized checks the complete Authorization header list for an inference request.
func (g GatewayServerConfig) Authorized(headers []string) bool {
	if g.NoAuth {
		return true
	}
	if len(headers) != 1 {
		return false
	}
	scheme, key, ok := strings.Cut(headers[0], " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") || key == "" || strings.ContainsAny(key, " \t") {
		return false
	}
	digest := sha256.Sum256([]byte(key))
	got := []byte(hex.EncodeToString(digest[:]))
	valid := 0
	for _, hash := range g.APIKeyHashes {
		valid |= subtle.ConstantTimeCompare(got, []byte(hash))
	}
	return valid == 1
}
