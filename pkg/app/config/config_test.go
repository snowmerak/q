package config

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/snowmerak/q/v2/pkg/domain"
	"github.com/snowmerak/q/v2/pkg/llm/gateway"
)

func TestLoadDefaultWhenMissingAndSaveRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load missing: %v", err)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate default: %v", err)
	}
	cfg.Tools.ApprovalMode = domain.ApprovalRequest
	cfg.LLM.Providers = []gateway.ProviderConfig{
		{ID: "local", Type: "openai-compatible", Prefix: "local", Enabled: true, BaseURL: "http://127.0.0.1:11888/v1", APIKey: "inline-secret"},
	}
	if err := Save(path, cfg); err != nil {
		t.Fatalf("Save: %v", err)
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatalf("Load saved: %v", err)
	}
	if loaded.Tools.ApprovalMode != domain.ApprovalRequest {
		t.Fatalf("ApprovalMode = %q, want request", loaded.Tools.ApprovalMode)
	}
	redacted := loaded.Redact()
	if redacted.LLM.Providers[0].APIKey != "" {
		t.Fatalf("expected redacted APIKey to be empty")
	}
}

func TestGatewayConfig(t *testing.T) {
	cfg, err := Parse([]byte(`{"version":2}`))
	if err != nil {
		t.Fatal(err)
	}
	g := &cfg.Server.Gateway
	if g.Enabled || g.NoAuth || g.Address() != "127.0.0.1:17072" {
		t.Fatalf("unsafe defaults: %+v", g)
	}
	g.Enabled = true
	if cfg.Validate() == nil {
		t.Fatal("accepted gateway without keys")
	}
	g.NoAuth = true
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	g.APIKeyHashes = []string{"not-a-digest"}
	if cfg.Validate() == nil {
		t.Fatal("accepted malformed hash")
	}
	g.APIKeyHashes = nil
	cfg.Server.MobileWeb.Enabled = true
	for _, port := range []int{-1, 65536, 17070, 17071} {
		g.Port = port
		if cfg.Validate() == nil {
			t.Errorf("accepted invalid or conflicting port %d", port)
		}
	}
	g.Port = 17072
	g.ListenIP = "invalid"
	if cfg.Validate() == nil {
		t.Fatal("accepted invalid gateway IP")
	}
}

func TestParseRejectsUnknownFields(t *testing.T) {
	_, err := Parse([]byte(`{"version":2,"unknown_top_level":true}`))
	if err == nil {
		t.Fatal("expected error for unknown field")
	}
}

func TestDiffRestartRequired(t *testing.T) {
	a := Default()
	b := Default()
	b.Tools.ApprovalMode = domain.ApprovalBypass
	if fields := DiffRestartRequired(a, b); len(fields) != 0 {
		t.Fatalf("expected no restart fields, got %v", fields)
	}
	b.Server.Listen = "127.0.0.1:19090"
	b.Storage.RDB.Driver = "postgres"
	fields := DiffRestartRequired(a, b)
	if len(fields) != 2 {
		t.Fatalf("expected 2 restart fields, got %v", fields)
	}
}

func TestWatcherRetainsPreviousConfigOnInvalidWrite(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, FileName)
	initial := Default()
	if err := Save(path, initial); err != nil {
		t.Fatalf("Save initial: %v", err)
	}

	var changed atomic.Int32
	var errored atomic.Int32
	w, err := StartWatcher(context.Background(), path, initial, func(_, _ Config) {
		changed.Add(1)
	}, func(error) {
		errored.Add(1)
	})
	if err != nil {
		t.Fatalf("StartWatcher: %v", err)
	}
	defer func() { _ = w.Close() }()

	// Invalid JSON must trigger error without replacing Current().
	if err := os.WriteFile(path, []byte(`{invalid json`), 0o600); err != nil {
		t.Fatalf("write invalid json: %v", err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && errored.Load() == 0 {
		time.Sleep(50 * time.Millisecond)
	}
	if errored.Load() == 0 {
		t.Fatal("expected watcher error callback on invalid JSON")
	}
	if got := w.Current().Tools.ApprovalMode; got != domain.ApprovalAutoDetection {
		t.Fatalf("expected previous valid config preserved, got %q", got)
	}

	// Valid update must apply cleanly.
	updated := Default()
	updated.Tools.ApprovalMode = domain.ApprovalBypass
	if err := Save(path, updated); err != nil {
		t.Fatalf("Save updated: %v", err)
	}
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && changed.Load() == 0 {
		time.Sleep(50 * time.Millisecond)
	}
	if changed.Load() == 0 || w.Current().Tools.ApprovalMode != domain.ApprovalBypass {
		t.Fatalf("expected hot-reload to apply ApprovalBypass, changed=%d current=%q", changed.Load(), w.Current().Tools.ApprovalMode)
	}
}

func TestWatcherDetectsSameMetadataReplacementOnce(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, FileName)
	initial := Default()
	initial.LLM.Roles.ChatModel = "alpha/m1"
	if err := Save(path, initial); err != nil {
		t.Fatalf("Save initial: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	updated := initial
	updated.LLM.Roles.ChatModel = "bravo/m1"
	if err := Save(filepath.Join(dir, ".candidate"), updated); err != nil {
		t.Fatal(err)
	}
	candPath := filepath.Join(dir, ".candidate")
	if err := os.Chtimes(candPath, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	candInfo, err := os.Stat(candPath)
	if err != nil {
		t.Fatal(err)
	}
	if candInfo.Size() != info.Size() {
		t.Fatalf("fixture sizes differ: %d vs %d", info.Size(), candInfo.Size())
	}

	var changed atomic.Int32
	w, err := StartWatcher(context.Background(), path, initial, func(_, _ Config) {
		changed.Add(1)
	}, nil)
	if err != nil {
		t.Fatalf("StartWatcher: %v", err)
	}
	defer func() { _ = w.Close() }()

	if err := os.Rename(candPath, path); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && changed.Load() == 0 {
		time.Sleep(20 * time.Millisecond)
	}
	if got := changed.Load(); got != 1 {
		t.Fatalf("changed = %d, want 1", got)
	}
	if got := w.Current().LLM.Roles.ChatModel; got != "bravo/m1" {
		t.Fatalf("ChatModel = %q, want bravo/m1", got)
	}
	// Replacing with identical content must not fire again.
	dupPath := filepath.Join(dir, ".dup")
	if err := Save(dupPath, updated); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(dupPath, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(dupPath, path); err != nil {
		t.Fatal(err)
	}
	time.Sleep(350 * time.Millisecond)
	if got := changed.Load(); got != 1 {
		t.Fatalf("changed after identical rewrite = %d, want 1", got)
	}
}

func TestValidateEmbeddingsProviderID(t *testing.T) {
	base := Default()
	base.LLM.Providers = []gateway.ProviderConfig{
		{ID: "openai", Type: "openai-compatible", Prefix: "openai", Enabled: true, BaseURL: "https://api.openai.com/v1"},
		{ID: "anthropic", Type: "anthropic", Prefix: "anthropic", Enabled: true, BaseURL: "https://api.anthropic.com"},
	}

	valid := base
	valid.Embeddings = EmbeddingsConfig{
		Enabled:    true,
		ProviderID: "openai",
		Model:      "text-embedding-3-small",
		Dimensions: 1536,
	}
	if err := valid.Validate(); err != nil {
		t.Fatalf("expected valid provider_id embeddings config, got %v", err)
	}

	missingProvider := valid
	missingProvider.Embeddings.ProviderID = "unknown"
	if err := missingProvider.Validate(); err == nil {
		t.Fatal("expected error when embeddings.provider_id does not exist in llm.providers")
	}

	unsupportedType := valid
	unsupportedType.Embeddings.ProviderID = "anthropic"
	if err := unsupportedType.Validate(); err == nil {
		t.Fatal("expected error when embeddings.provider_id points to non-embedding provider type")
	}

	missingEndpoint := valid
	missingEndpoint.Embeddings.ProviderID = ""
	missingEndpoint.Embeddings.BaseURL = ""
	if err := missingEndpoint.Validate(); err == nil {
		t.Fatal("expected error when neither embeddings.provider_id nor base_url is configured")
	}
}

func TestValidateASRConfig(t *testing.T) {
	def := Default()
	if def.ASR.TimeoutMS != 240000 || def.ASR.VoiceSendMode != "draft" || def.ASR.VADMode != "rms" || def.ASR.SilenceMS != 1500 || def.ASR.Enabled {
		t.Fatalf("unexpected default ASR config: %+v", def.ASR)
	}

	parsed, err := Parse([]byte(`{"version":2,"asr":{"enabled":true,"base_url":"http://192.168.219.119/v1","api_key_env":"TIINY_API_KEY","model":"Qwen/Qwen3-ASR-1.7B","voice_send_mode":"draft","vad_mode":"silero","silence_ms":2200}}`))
	if err != nil {
		t.Fatalf("expected valid standalone ASR config, got %v", err)
	}
	if parsed.ASR.TimeoutMS != 240000 || parsed.ASR.VoiceSendMode != "draft" || parsed.ASR.VADMode != "silero" || parsed.ASR.SilenceMS != 2200 {
		t.Fatalf("unexpected parsed ASR defaults: %+v", parsed.ASR)
	}

	base := Default()
	base.LLM.Providers = []gateway.ProviderConfig{
		{ID: "openai", Type: "openai-compatible", Prefix: "openai", Enabled: true, BaseURL: "https://api.openai.com/v1"},
		{ID: "anthropic", Type: "anthropic", Prefix: "anthropic", Enabled: true, BaseURL: "https://api.anthropic.com"},
	}
	base.ASR = ASRConfig{
		Enabled:    true,
		ProviderID: "openai",
		Model:      "whisper-1",
	}
	base = base.withDefaults()
	if err := base.Validate(); err != nil {
		t.Fatalf("expected valid provider_id ASR config, got %v", err)
	}

	badMode := base
	badMode.ASR.VoiceSendMode = "instant"
	if err := badMode.Validate(); err == nil {
		t.Fatal("expected error for invalid asr.voice_send_mode")
	}

	badVAD := base
	badVAD.ASR.VADMode = "webrtc"
	if err := badVAD.Validate(); err == nil {
		t.Fatal("expected error for invalid asr.vad_mode")
	}

	offVAD := base
	offVAD.ASR.VADMode = "off"
	if err := offVAD.Validate(); err != nil {
		t.Fatalf("expected valid off asr.vad_mode, got %v", err)
	}

	shortSilence := base
	shortSilence.ASR.SilenceMS = 100
	if err := shortSilence.Validate(); err == nil {
		t.Fatal("expected error for too small asr.silence_ms")
	}

	longSilence := base
	longSilence.ASR.SilenceMS = 20000
	if err := longSilence.Validate(); err == nil {
		t.Fatal("expected error for too large asr.silence_ms")
	}

	missingModel := base
	missingModel.ASR.Model = ""
	if err := missingModel.Validate(); err == nil {
		t.Fatal("expected error when enabled asr has empty model")
	}

	unsupportedType := base
	unsupportedType.ASR.ProviderID = "anthropic"
	if err := unsupportedType.Validate(); err == nil {
		t.Fatal("expected error when asr.provider_id points to anthropic provider")
	}

	missingEndpoint := base
	missingEndpoint.ASR.ProviderID = ""
	missingEndpoint.ASR.BaseURL = ""
	if err := missingEndpoint.Validate(); err == nil {
		t.Fatal("expected error when neither asr.provider_id nor base_url is set")
	}
}

func TestValidateRoleReasoningEfforts(t *testing.T) {
	cfg := Default()
	cfg.LLM.Roles = LLMRolesConfig{
		ChatModel:             "openai/gpt-5",
		ChatReasoningEffort:   "medium",
		MemoryModel:           "openai/gpt-5-mini",
		MemoryReasoningEffort: "low",
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("expected valid role reasoning efforts, got %v", err)
	}

	for name, mutate := range map[string]func(*LLMRolesConfig){
		"chat":   func(r *LLMRolesConfig) { r.ChatReasoningEffort = " high" },
		"memory": func(r *LLMRolesConfig) { r.MemoryReasoningEffort = "low " },
	} {
		bad := cfg
		mutate(&bad.LLM.Roles)
		if err := bad.Validate(); err == nil {
			t.Fatalf("expected surrounding whitespace validation error for %s reasoning_effort", name)
		}
	}
}

func TestParseIgnoresRemovedSubagentAndDelegationFields(t *testing.T) {
	raw := []byte(`{
		"version": 2,
		"llm": {
			"roles": {
				"chat_model": "openai/gpt-5",
				"subagent_model": "openai/gpt-5-mini",
				"subagent_reasoning_effort": "high"
			}
		},
		"tools": {
			"max_delegation_depth": 2
		}
	}`)
	cfg, err := Parse(raw)
	if err != nil {
		t.Fatalf("expected legacy subagent/delegation fields to load cleanly, got %v", err)
	}
	if cfg.LLM.Roles.ChatModel != "openai/gpt-5" {
		t.Fatalf("unexpected chat_model: %q", cfg.LLM.Roles.ChatModel)
	}
	if _, err := Parse([]byte(`{"version":2,"unknown_top_level":true}`)); err == nil {
		t.Fatal("expected unknown top-level field to remain rejected")
	}
}

func TestValidateModelBehaviors(t *testing.T) {
	temp := 0.0
	topP := 0.95
	cfg := Default()
	cfg.LLM.ModelBehaviors = map[string]gateway.ModelBehavior{
		"deepinfra/deepseek-ai/DeepSeek-V4.1-Flash-1017": {
			OutputLimit:              4096,
			OutputTokenField:         "max_tokens",
			AllowMissingFinishReason: true,
			Sampling: &gateway.ModelSampling{
				Temperature: &temp,
				TopP:        &topP,
			},
		},
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("expected valid model_behaviors config, got %v", err)
	}
	if got := cfg.GatewayConfig().ModelBehaviors["deepinfra/deepseek-ai/DeepSeek-V4.1-Flash-1017"].OutputLimit; got != 4096 {
		t.Fatalf("GatewayConfig did not forward ModelBehaviors, got %d", got)
	}

	badTopP := 1.5
	bad := Default()
	bad.LLM.ModelBehaviors = map[string]gateway.ModelBehavior{
		"local/m": {Sampling: &gateway.ModelSampling{TopP: &badTopP}},
	}
	if err := bad.Validate(); err == nil {
		t.Fatal("expected out-of-range top_p validation error")
	}
}

func TestLoomGCConfigDefaultsValidationAndReload(t *testing.T) {
	cfg := Default()
	if cfg.Storage.Blob.LoomGC.Disabled {
		t.Fatal("expected default LoomGC.Disabled to be false")
	}
	if cfg.Storage.Blob.LoomGC.TriggerRatio != 0.80 || cfg.Storage.Blob.LoomGC.TargetRatio != 0.60 || cfg.Storage.Blob.LoomGC.GraceHours != 1 {
		t.Fatalf("unexpected default LoomGC: %+v", cfg.Storage.Blob.LoomGC)
	}

	path := filepath.Join(t.TempDir(), FileName)
	cfg.Storage.Blob.LoomGC.Disabled = true
	cfg.Storage.Blob.LoomGC.TriggerRatio = 0.85
	cfg.Storage.Blob.LoomGC.TargetRatio = 0.55
	cfg.Storage.Blob.LoomGC.GraceHours = 6
	if err := Save(path, cfg); err != nil {
		t.Fatalf("Save LoomGC config: %v", err)
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatalf("Load LoomGC config: %v", err)
	}
	if !loaded.Storage.Blob.LoomGC.Disabled || loaded.Storage.Blob.LoomGC.TriggerRatio != 0.85 || loaded.Storage.Blob.LoomGC.TargetRatio != 0.55 || loaded.Storage.Blob.LoomGC.GraceHours != 6 {
		t.Fatalf("unexpected loaded LoomGC: %+v", loaded.Storage.Blob.LoomGC)
	}

	cases := []struct {
		name   string
		mutate func(*Config)
	}{
		{"artifact_gt_store", func(c *Config) {
			c.Storage.Blob.LoomMaxArtifactBytes = 100
			c.Storage.Blob.LoomMaxStoreBytes = 50
		}},
		{"target_non_positive", func(c *Config) { c.Storage.Blob.LoomGC.TargetRatio = -0.1 }},
		{"trigger_lte_target", func(c *Config) {
			c.Storage.Blob.LoomGC.TargetRatio = 0.70
			c.Storage.Blob.LoomGC.TriggerRatio = 0.70
		}},
		{"trigger_gte_one", func(c *Config) { c.Storage.Blob.LoomGC.TriggerRatio = 1.0 }},
		{"grace_too_low", func(c *Config) { c.Storage.Blob.LoomGC.GraceHours = -1 }},
		{"grace_too_high", func(c *Config) { c.Storage.Blob.LoomGC.GraceHours = 8761 }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := Default()
			tc.mutate(&c)
			if err := c.Validate(); err == nil {
				t.Fatalf("expected validation error for %s", tc.name)
			}
		})
	}

	prev := Default()
	next := Default()
	next.Storage.Blob.MaxUploadBytes = 40 << 20
	next.Storage.Blob.LoomMaxArtifactBytes = 32 << 20
	next.Storage.Blob.LoomMaxStoreBytes = 128 << 20
	next.Storage.Blob.LoomGC.Disabled = true
	next.Storage.Blob.LoomGC.GraceHours = 4
	if fields := DiffRestartRequired(prev, next); len(fields) != 0 {
		t.Fatalf("expected hot-reloadable blob/loom fields not to require restart, got %v", fields)
	}

	nextDriver := Default()
	nextDriver.Storage.Blob.Driver = "s3"
	if fields := DiffRestartRequired(prev, nextDriver); len(fields) != 1 || fields[0] != "storage.blob" {
		t.Fatalf("expected driver change to require storage.blob restart, got %v", fields)
	}
}

func TestMaxToolRoundsConfig(t *testing.T) {
	cfg := Default()
	if cfg.Tools.MaxToolRounds != 120 {
		t.Fatalf("expected default MaxToolRounds=120, got %d", cfg.Tools.MaxToolRounds)
	}
	parsed, err := Parse([]byte(`{"version":2,"tools":{"approval_mode":"auto-detection","max_tool_rounds":250}}`))
	if err != nil {
		t.Fatalf("Parse valid max_tool_rounds: %v", err)
	}
	if parsed.Tools.MaxToolRounds != 250 {
		t.Fatalf("expected parsed MaxToolRounds=250, got %d", parsed.Tools.MaxToolRounds)
	}
	if fields := DiffRestartRequired(cfg, parsed); len(fields) != 0 {
		t.Fatalf("expected tools.max_tool_rounds hot-reloadable, got restart fields %v", fields)
	}
	for _, bad := range []int{-1, 1001} {
		invalid := Default()
		invalid.Tools.MaxToolRounds = bad
		if err := invalid.Validate(); err == nil {
			t.Fatalf("expected validation error for max_tool_rounds=%d", bad)
		}
	}
}

func TestMobileWebAndStartAtLoginConfig(t *testing.T) {
	cfg := Default()
	if cfg.Server.MobileWeb.Enabled {
		t.Fatal("expected default MobileWeb.Enabled=false")
	}
	if cfg.Server.MobileWeb.ListenIP != "0.0.0.0" || cfg.Server.MobileWeb.Port != 17071 {
		t.Fatalf("unexpected default MobileWeb: %+v", cfg.Server.MobileWeb)
	}
	if cfg.Server.EffectiveStartAtLogin() {
		t.Fatal("expected EffectiveStartAtLogin=false when StartAtLogin is nil and MobileWeb is disabled")
	}

	cfg.Server.MobileWeb.Enabled = true
	if !cfg.Server.EffectiveStartAtLogin() {
		t.Fatal("expected EffectiveStartAtLogin=true when StartAtLogin is nil and MobileWeb is enabled")
	}
	disabled := false
	cfg.Server.StartAtLogin = &disabled
	if cfg.Server.EffectiveStartAtLogin() {
		t.Fatal("expected explicit StartAtLogin=false to override MobileWeb.Enabled=true")
	}

	path := filepath.Join(t.TempDir(), FileName)
	cfg.Server.MobileWeb = MobileWebConfig{Enabled: true, ListenIP: "127.0.0.1", Port: 18080}
	if err := Save(path, cfg); err != nil {
		t.Fatalf("Save mobile web config: %v", err)
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatalf("Load mobile web config: %v", err)
	}
	if !loaded.Server.MobileWeb.Enabled || loaded.Server.MobileWeb.ListenIP != "127.0.0.1" || loaded.Server.MobileWeb.Port != 18080 {
		t.Fatalf("unexpected loaded MobileWeb: %+v", loaded.Server.MobileWeb)
	}
	if loaded.Server.StartAtLogin == nil || *loaded.Server.StartAtLogin {
		t.Fatalf("expected loaded StartAtLogin=false, got %v", loaded.Server.StartAtLogin)
	}

	prev := Default()
	next := Default()
	next.Server.MobileWeb = MobileWebConfig{Enabled: true, ListenIP: "0.0.0.0", Port: 19090}
	enabled := true
	next.Server.StartAtLogin = &enabled
	if fields := DiffRestartRequired(prev, next); len(fields) != 0 {
		t.Fatalf("expected mobile_web and start_at_login to hot-reload without restart, got %v", fields)
	}

	badIP := Default()
	badIP.Server.MobileWeb.ListenIP = "not-an-ip"
	if err := badIP.Validate(); err == nil {
		t.Fatal("expected invalid listen_ip error")
	}

	badPort := Default()
	badPort.Server.MobileWeb.Port = 70000
	if err := badPort.Validate(); err == nil {
		t.Fatal("expected invalid port error")
	}

	conflict := Default()
	conflict.Server.Listen = "127.0.0.1:17070"
	conflict.Server.MobileWeb = MobileWebConfig{Enabled: true, ListenIP: "0.0.0.0", Port: 17070}
	if err := conflict.Validate(); err == nil {
		t.Fatal("expected conflict error with server.listen")
	}
}
