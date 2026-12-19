package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	llmprovider "github.com/snowmerak/q/v2/pkg/llm"
)

func TestModelCacheWarmsAtStartupAndServesReadsWithoutDiscovery(t *testing.T) {
	var modelRequests atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/v1/models" {
			http.NotFound(writer, request)
			return
		}
		modelRequests.Add(1)
		_, _ = io.WriteString(writer, `{"object":"list","data":[{"id":"cached-model"}]}`)
	}))
	defer upstream.Close()

	gateway, err := New(Config{Providers: []ProviderConfig{{
		ID: "local", Type: "openai-compatible", Enabled: true, BaseURL: upstream.URL + "/v1",
	}}})
	if err != nil {
		t.Fatal(err)
	}
	defer gateway.Close()
	if got := modelRequests.Load(); got != 1 {
		t.Fatalf("startup model requests = %d, want 1", got)
	}

	for range 3 {
		models, err := gateway.Models(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if len(models) != 1 || models[0].ID != "local/cached-model" {
			t.Fatalf("models = %#v", models)
		}
	}
	if _, err := gateway.Model(t.Context(), "local/cached-model"); err != nil {
		t.Fatal(err)
	}
	if got := modelRequests.Load(); got != 1 {
		t.Fatalf("model requests after cache reads = %d, want 1", got)
	}
}

func TestGatewayACPDiscoveryAndModelOverrides(t *testing.T) {
	command, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	gw, err := NewContext(t.Context(), Config{Providers: []ProviderConfig{{
		ID: "agent", Prefix: "local", Type: "acp", Enabled: true,
		ACP: ACPConfig{
			Command: command, Args: []string{"-test.run=^TestGatewayACPAgent$"},
			WorkingDirectory: t.TempDir(), Environment: map[string]string{"Q_ACP_GATEWAY_AGENT": "1"},
		},
		ModelMetadata: map[string]llmprovider.ModelMetadata{
			"neon": {ContextLength: 8192, Capabilities: &llmprovider.ModelCapabilities{
				Reasoning: &llmprovider.ReasoningCapabilities{Supported: true, Control: llmprovider.ReasoningControlFixed},
			}},
		},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = gw.Close() })
	if gw.routes["local"].providerKind != "acp" || gw.modelRefreshTimeout != 20*time.Second {
		t.Fatalf("kind = %s, refresh timeout = %s", gw.routes["local"].providerKind, gw.modelRefreshTimeout)
	}
	models, err := gw.Models(t.Context())
	if err != nil || len(models) != 1 {
		t.Fatalf("models = %+v, error = %v", models, err)
	}
	model := models[0]
	capabilities := model.Capabilities
	if model.ID != "local/neon" || model.ContextLength != 8192 || capabilities == nil ||
		capabilities.ToolCalling == nil || *capabilities.ToolCalling || capabilities.Reasoning == nil ||
		capabilities.Reasoning.Control != llmprovider.ReasoningControlFixed || capabilities.ACP == nil {
		t.Fatalf("model = %+v, capabilities = %+v", model, capabilities)
	}
	if got := capabilities.ACP; got.AgentName != "gateway-agent" || got.AgentVersion != "1" ||
		got.DefaultMode != "ask" || !slices.Equal(got.AvailableModes, []string{"ask", "plan"}) {
		t.Fatalf("ACP metadata = %+v", got)
	}
	capabilities.ACP.AvailableModes[0] = "mutated"
	capabilities.ACP.AgentName = "mutated"
	cached, err := gw.Model(t.Context(), "local/neon")
	if err != nil || cached.Capabilities.ACP.AgentName != "gateway-agent" || cached.Capabilities.ACP.AvailableModes[0] != "ask" {
		t.Fatalf("cached model = %+v, error = %v", cached, err)
	}

	var acpOnly llmprovider.Model
	if err := json.Unmarshal([]byte(`{"id":"local/test","capabilities":{"acp":{"default_mode":"ask"}}}`), &acpOnly); err != nil ||
		acpOnly.Capabilities == nil || acpOnly.Capabilities.ACP == nil || acpOnly.Capabilities.ACP.DefaultMode != "ask" {
		t.Fatalf("ACP-only model = %+v, error = %v", acpOnly, err)
	}
}

func TestGatewayACPAgent(t *testing.T) {
	if os.Getenv("Q_ACP_GATEWAY_AGENT") != "1" {
		return
	}
	in, out := json.NewDecoder(os.Stdin), json.NewEncoder(os.Stdout)
	for {
		var message struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params struct {
				CWD        string   `json:"cwd"`
				MCPServers []string `json:"mcpServers"`
			} `json:"params"`
		}
		if err := in.Decode(&message); err != nil {
			return
		}
		result := `{}`
		switch message.Method {
		case "initialize":
			result = `{"protocolVersion":1,"agentInfo":{"name":"gateway-agent","version":"1"},
				"agentCapabilities":{"sessionCapabilities":{"close":{}}}}`
		case "session/new":
			actual, actualErr := os.Stat(".")
			requested, requestedErr := os.Stat(message.Params.CWD)
			if actualErr != nil || requestedErr != nil || !os.SameFile(actual, requested) ||
				message.Params.MCPServers == nil || len(message.Params.MCPServers) != 0 {
				t.Fatalf("invalid session params: %+v, path errors: %v, %v", message.Params, actualErr, requestedErr)
			}
			result = `{"sessionId":"probe","models":{"availableModels":[{"modelId":"neon"}]},
				"modes":{"availableModes":[{"id":"ask"},{"id":"plan"}],"currentModeId":"ask"}}`
		case "session/close":
		default:
			t.Fatalf("unexpected method %q", message.Method)
		}
		if err := out.Encode(map[string]any{"jsonrpc": "2.0", "id": message.ID, "result": json.RawMessage(result)}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestUnavailableDynamicProviderIsOmitted(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		_, _ = io.WriteString(writer, `{"object":"list","data":[{"id":"healthy-model"}]}`)
	}))
	defer upstream.Close()
	deadUpstream := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	deadURL := deadUpstream.URL
	deadUpstream.Close()

	gateway, err := New(Config{
		ModelCacheRefreshTimeout: "1s",
		Providers: []ProviderConfig{
			{ID: "dead", Type: "openai-compatible", Enabled: true, BaseURL: deadURL + "/v1"},
			{ID: "healthy", Type: "openai-compatible", Enabled: true, BaseURL: upstream.URL + "/v1"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer gateway.Close()

	models, err := gateway.Models(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 1 || models[0].ID != "healthy/healthy-model" {
		t.Fatalf("models = %#v", models)
	}
	request := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	response := httptest.NewRecorder()
	gateway.Handler().ServeHTTP(response, request)
	if response.Code != http.StatusOK || strings.Contains(response.Body.String(), `"error"`) {
		t.Fatalf("model endpoint status=%d body=%s", response.Code, response.Body.String())
	}
}

func TestFailedRefreshRemovesDynamicProviderFromCache(t *testing.T) {
	var unavailable atomic.Bool
	upstream := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if unavailable.Load() {
			http.Error(writer, "unavailable", http.StatusServiceUnavailable)
			return
		}
		_, _ = io.WriteString(writer, `{"object":"list","data":[{"id":"temporary-model"}]}`)
	}))
	defer upstream.Close()

	gateway, err := New(Config{Providers: []ProviderConfig{{
		ID: "local", Type: "openai-compatible", Enabled: true, BaseURL: upstream.URL + "/v1",
	}}})
	if err != nil {
		t.Fatal(err)
	}
	defer gateway.Close()

	unavailable.Store(true)
	gateway.refreshModelCache(t.Context())
	models, err := gateway.Models(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 0 {
		t.Fatalf("models after failed refresh = %#v", models)
	}
}

func TestModelCacheRefreshLoopRefreshesPeriodically(t *testing.T) {
	var modelRequests atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		modelRequests.Add(1)
		_, _ = io.WriteString(writer, `{"object":"list","data":[{"id":"periodic-model"}]}`)
	}))
	defer upstream.Close()
	provider, err := buildProvider(ProviderConfig{
		ID: "local", Type: "openai-compatible", Enabled: true, BaseURL: upstream.URL + "/v1",
	})
	if err != nil {
		t.Fatal(err)
	}
	routeEntry := &route{id: "local", prefix: "local", provider: provider}
	gateway := &Gateway{
		order: []*route{routeEntry}, modelRefreshInterval: 10 * time.Millisecond,
		modelRefreshTimeout: time.Second,
	}
	ctx, cancel := context.WithCancel(t.Context())
	gateway.cacheWG.Add(1)
	go gateway.refreshModelCacheLoop(ctx)
	t.Cleanup(func() {
		cancel()
		gateway.cacheWG.Wait()
		_ = provider.Close()
	})

	deadline := time.NewTimer(time.Second)
	defer deadline.Stop()
	poll := time.NewTicker(5 * time.Millisecond)
	defer poll.Stop()
	for {
		select {
		case <-deadline.C:
			t.Fatalf("periodic model refresh did not run; requests = %d", modelRequests.Load())
		case <-poll.C:
			models := routeEntry.modelsFromCache()
			if len(models) == 1 && models[0].ID == "local/periodic-model" {
				return
			}
		}
	}
}

func TestModelCacheRefreshIntervalBounds(t *testing.T) {
	for _, interval := range []string{"4m59s", "30m1s"} {
		if _, _, err := modelCacheSettings(Config{ModelCacheRefreshInterval: interval}); err == nil {
			t.Fatalf("model cache interval %q was accepted", interval)
		}
	}
	interval, timeout, err := modelCacheSettings(Config{ModelCacheRefreshInterval: "5m"})
	if err != nil {
		t.Fatal(err)
	}
	if interval != 5*time.Minute || timeout != defaultModelCacheRefreshTimeout {
		t.Fatalf("model cache settings = %s, %s", interval, timeout)
	}
}

func TestModelsAndChatRouting(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/v1/models":
			if request.Header.Get("Authorization") != "Bearer backend-secret" {
				t.Errorf("model authorization = %q", request.Header.Get("Authorization"))
			}
			_, _ = io.WriteString(writer, `{"object":"list","data":[{"id":"vendor/model-a","object":"model","owned_by":"vendor","max_model_len":262144,"reasoning":{"supported_efforts":["high","medium","low"],"default_effort":"medium"}}]}`)
		case "/v1/chat/completions":
			if request.Header.Get("Authorization") != "Bearer backend-secret" {
				t.Errorf("chat authorization = %q", request.Header.Get("Authorization"))
			}
			if request.Header.Get("X-OpenRouter-Cache") != "true" ||
				request.Header.Get("X-OpenRouter-Cache-TTL") != "600" ||
				request.Header.Get("X-Grok-Conv-Id") != "conversation-1" {
				t.Errorf("forwarded headers = %#v", request.Header)
			}
			if request.Header.Get("X-Not-Allowed") != "" {
				t.Errorf("unexpected forwarded header = %q", request.Header.Get("X-Not-Allowed"))
			}
			var body map[string]any
			if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			if body["model"] != "vendor/model-a" || body["prompt_cache_key"] != "cache-key-1" {
				t.Errorf("upstream body = %#v", body)
			}
			if body["reasoning"].(map[string]any)["effort"] != "high" {
				t.Errorf("reasoning = %#v", body["reasoning"])
			}
			if body["cache_control"].(map[string]any)["type"] != "ephemeral" {
				t.Errorf("default cache body = %#v", body["cache_control"])
			}
			messages := body["messages"].([]any)
			content := messages[0].(map[string]any)["content"].([]any)
			if content[0].(map[string]any)["cache_control"].(map[string]any)["type"] != "ephemeral" {
				t.Errorf("content cache breakpoint = %#v", content)
			}
			writer.Header().Set("X-OpenRouter-Cache-Status", "HIT")
			_, _ = io.WriteString(writer, `{"id":"chat_1","model":"vendor/model-a","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"prompt_tokens_details":{"cached_tokens":8},"completion_tokens":1,"total_tokens":11}}`)
		default:
			http.NotFound(writer, request)
		}
	}))
	defer upstream.Close()

	gateway, err := New(Config{Providers: []ProviderConfig{{
		ID: "router", Type: "openrouter", Prefix: "openrouter", Enabled: true,
		BaseURL: upstream.URL + "/v1", APIKey: "backend-secret",
		Body: map[string]any{"cache_control": map[string]any{"type": "ephemeral"}},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	defer gateway.Close()
	server := httptest.NewServer(gateway.Handler())
	defer server.Close()

	modelResponse, err := http.Get(server.URL + "/v1/models")
	if err != nil {
		t.Fatal(err)
	}
	defer modelResponse.Body.Close()
	var models struct {
		Data []struct {
			ID            string                         `json:"id"`
			ContextLength int64                          `json:"context_length"`
			Capabilities  *llmprovider.ModelCapabilities `json:"capabilities"`
		} `json:"data"`
	}
	if err := json.NewDecoder(modelResponse.Body).Decode(&models); err != nil {
		t.Fatal(err)
	}
	modelReasoning := models.Data[0].Capabilities.Reasoning
	if len(models.Data) != 1 || models.Data[0].ID != "openrouter/vendor/model-a" ||
		models.Data[0].ContextLength != 262144 || modelReasoning.DefaultEffort != "medium" ||
		!slices.Equal(modelReasoning.SupportedEfforts, []string{"high", "medium", "low"}) {
		t.Fatalf("models = %#v", models.Data)
	}
	detailResponse, err := http.Get(server.URL + "/v1/models/openrouter/vendor/model-a")
	if err != nil {
		t.Fatal(err)
	}
	defer detailResponse.Body.Close()
	var detail struct {
		ID            string                         `json:"id"`
		ContextLength int64                          `json:"context_length"`
		Capabilities  *llmprovider.ModelCapabilities `json:"capabilities"`
	}
	if err := json.NewDecoder(detailResponse.Body).Decode(&detail); err != nil {
		t.Fatal(err)
	}
	detailReasoning := detail.Capabilities.Reasoning
	if detailResponse.StatusCode != http.StatusOK || detail.ID != "openrouter/vendor/model-a" ||
		detail.ContextLength != 262144 || detailReasoning.DefaultEffort != "medium" ||
		!slices.Equal(detailReasoning.SupportedEfforts, []string{"high", "medium", "low"}) {
		t.Fatalf("model detail status=%d body=%#v", detailResponse.StatusCode, detail)
	}

	body := `{"model":"openrouter/vendor/model-a","messages":[{"role":"user","content":[{"type":"text","text":"hello","cache_control":{"type":"ephemeral"}}]}],"prompt_cache_key":"cache-key-1","reasoning_effort":"high"}`
	request, err := http.NewRequest(http.MethodPost, server.URL+"/v1/chat/completions", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer gateway-client-secret")
	request.Header.Set("X-OpenRouter-Cache", "true")
	request.Header.Set("X-OpenRouter-Cache-TTL", "600")
	request.Header.Set("X-Grok-Conv-Id", "conversation-1")
	request.Header.Set("X-Not-Allowed", "do-not-forward")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		data, _ := io.ReadAll(response.Body)
		t.Fatalf("status = %d: %s", response.StatusCode, data)
	}
	if response.Header.Get("X-OpenRouter-Cache-Status") != "HIT" {
		t.Fatalf("cache status = %q", response.Header.Get("X-OpenRouter-Cache-Status"))
	}
	var completion struct {
		Model string `json:"model"`
		Usage struct {
			PromptDetails struct {
				CachedTokens int `json:"cached_tokens"`
			} `json:"prompt_tokens_details"`
		} `json:"usage"`
	}
	if err := json.NewDecoder(response.Body).Decode(&completion); err != nil {
		t.Fatal(err)
	}
	if completion.Model != "openrouter/vendor/model-a" || completion.Usage.PromptDetails.CachedTokens != 8 {
		t.Fatalf("completion = %#v", completion)
	}
}

func TestStaticModelAllowlistIsEnrichedFromUpstream(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/v1/models" {
			http.NotFound(writer, request)
			return
		}
		_, _ = io.WriteString(writer, `{"object":"list","data":[`+
			`{"id":"allowed","context_window":131072,"max_tokens":4096,"supported_parameters":["tools"],"capabilities":{"reasoning":{"supported":true,"control":"effort","supported_efforts":["low","medium"],"default_effort":"medium"}}},`+
			`{"id":"not-allowed","context_window":262144}]}`)
	}))
	defer upstream.Close()

	gateway, err := New(Config{Providers: []ProviderConfig{{
		ID: "local", Type: "openai-compatible", Enabled: true,
		BaseURL: upstream.URL + "/v1", Models: []string{"allowed"},
		ModelMetadata: map[string]llmprovider.ModelMetadata{
			"allowed": {
				ContextLength: 200000, MaxOutputTokens: 8192,
				Capabilities: &llmprovider.ModelCapabilities{Reasoning: &llmprovider.ReasoningCapabilities{
					Supported: true, Control: llmprovider.ReasoningControlEffort,
					SupportedEfforts: []string{"low", "high"}, DefaultEffort: "high",
				}},
			},
		},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	defer gateway.Close()

	models, err := gateway.Models(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	reasoning := models[0].Capabilities.Reasoning
	if len(models) != 1 || models[0].ID != "local/allowed" ||
		models[0].ContextLength != 200000 || models[0].MaxOutputTokens != 8192 ||
		reasoning.DefaultEffort != "high" ||
		!slices.Equal(reasoning.SupportedEfforts, []string{"low", "high"}) {
		t.Fatalf("models = %#v", models)
	}
	if tools := models[0].Capabilities.ToolCalling; tools == nil || !*tools {
		t.Fatal("the reasoning override lost discovered tool support")
	}
}

func TestXAIModelsIncludeKnownReasoningCapabilities(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/v1/models" {
			http.NotFound(writer, request)
			return
		}
		_, _ = io.WriteString(writer, `{"object":"list","data":[`+
			`{"id":"grok-4.5","object":"model","owned_by":"xai"},`+
			`{"id":"grok-4.20-multi-agent","object":"model","owned_by":"xai"},`+
			`{"id":"grok-unknown","object":"model","owned_by":"xai"}]}`)
	}))
	defer upstream.Close()

	gateway, err := New(Config{Providers: []ProviderConfig{{
		ID: "grok", Type: "xai", Enabled: true, BaseURL: upstream.URL + "/v1", APIKey: "secret",
	}}})
	if err != nil {
		t.Fatal(err)
	}
	defer gateway.Close()

	models, err := gateway.Models(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 3 {
		t.Fatalf("models = %#v", models)
	}
	firstReasoning := models[0].Capabilities.Reasoning
	if models[0].ID != "grok/grok-4.5" || firstReasoning.DefaultEffort != "high" || !firstReasoning.Mandatory ||
		!slices.Equal(firstReasoning.SupportedEfforts, []string{"low", "medium", "high"}) {
		t.Fatalf("grok-4.5 = %#v", models[0])
	}
	if !slices.Equal(models[1].Capabilities.Reasoning.SupportedEfforts, []string{"low", "medium", "high", "xhigh"}) {
		t.Fatalf("grok-4.20-multi-agent = %#v", models[1])
	}
	if models[2].Capabilities != nil {
		t.Fatalf("unknown Grok model was guessed: %#v", models[2])
	}
	if profile := providerModelCapabilityProfile(ProviderConfig{
		Type: "openai-compatible", BaseURL: "https://api.x.ai/v1",
	}); profile != "xai" {
		t.Fatalf("xAI-compatible profile = %q", profile)
	}
	if profile := providerModelCapabilityProfile(ProviderConfig{
		Type: "openai-compatible", Kind: "grok", BaseURL: "https://gateway.example/v1",
	}); profile != "xai" {
		t.Fatalf("explicit Grok kind profile = %q", profile)
	}
	if profile := providerModelCapabilityProfile(ProviderConfig{
		Type: "openai-compatible", Kind: "openai", BaseURL: "https://api.x.ai/v1",
	}); profile != "" {
		t.Fatalf("explicit OpenAI kind was overridden by URL heuristic: %q", profile)
	}
}

func TestProviderKindValidation(t *testing.T) {
	for _, kind := range []string{"", "generic", "openai", "openai-compatible", "openrouter", "grok", "xai", "anthropic", "claude", "gemini", "codex", "codex-app-server"} {
		provider := ProviderConfig{ID: "custom", Type: "openai-compatible", Kind: kind, Enabled: true, BaseURL: "https://gateway.example/v1"}
		if err := provider.validate(); err != nil {
			t.Fatalf("kind %q: %v", kind, err)
		}
	}
	provider := ProviderConfig{ID: "custom", Type: "openai-compatible", Kind: "unknown", Enabled: true, BaseURL: "https://gateway.example/v1"}
	if err := provider.validate(); err == nil {
		t.Fatal("unsupported provider kind was accepted")
	}
}

func TestGeminiGatewayRoutes(t *testing.T) {
	t.Setenv("TEST_GATEWAY_GEMINI_KEY", "gateway-key")
	for _, test := range []struct {
		name            string
		body            map[string]any
		requestOverride string
		wantThresholds  map[string]string
	}{
		{name: "default", wantThresholds: map[string]string{
			"HARM_CATEGORY_HARASSMENT": "OFF", "HARM_CATEGORY_HATE_SPEECH": "OFF",
			"HARM_CATEGORY_SEXUALLY_EXPLICIT": "OFF", "HARM_CATEGORY_DANGEROUS_CONTENT": "OFF",
		}},
		{name: "configured", body: map[string]any{"safetySettings": []any{
			map[string]any{"category": "HARM_CATEGORY_HARASSMENT", "threshold": "BLOCK_ONLY_HIGH"},
		}}, wantThresholds: map[string]string{"HARM_CATEGORY_HARASSMENT": "BLOCK_ONLY_HIGH"}},
		{name: "request override", body: map[string]any{"safetySettings": []any{}},
			requestOverride: `,"safetySettings":[{"category":"HARM_CATEGORY_HARASSMENT","threshold":"BLOCK_LOW_AND_ABOVE"}]`,
			wantThresholds:  map[string]string{"HARM_CATEGORY_HARASSMENT": "BLOCK_LOW_AND_ABOVE"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			var discoveryCalls atomic.Int32
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("X-Goog-Api-Key") != "gateway-key" || r.Header.Get("X-Configured") != "configured" || r.Header.Get("Authorization") != "" {
					t.Errorf("upstream headers = %v", r.Header)
				}
				switch r.URL.Path {
				case "/v1beta/models":
					discoveryCalls.Add(1)
					if r.Method != http.MethodGet || r.URL.Query().Get("pageSize") != "1000" {
						t.Errorf("discovery request = %s %s", r.Method, r.URL)
					}
					_, _ = io.WriteString(w, `{"models":[{"name":"models/backend","supportedGenerationMethods":["generateContent"],"inputTokenLimit":123,"outputTokenLimit":45,"thinking":true},{"name":"models/embed","supportedGenerationMethods":["embedContent"]},{"name":"models/hidden","supportedGenerationMethods":["countTokens"]}]}`)
				case "/v1beta/models/backend:generateContent", "/v1beta/models/backend:streamGenerateContent":
					if r.Method != http.MethodPost || r.Header.Get("X-Forwarded-Test") != "caller" {
						t.Errorf("chat request = %s %s, headers = %v", r.Method, r.URL, r.Header)
					}
					var body struct {
						SafetySettings   []struct{ Category, Threshold string }
						GenerationConfig struct {
							ThinkingConfig struct{ ThinkingBudget int }
						}
						Reasoning json.RawMessage
					}
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Error(err)
					}
					if len(body.SafetySettings) != len(test.wantThresholds) {
						t.Errorf("safetySettings = %#v", body.SafetySettings)
					}
					for _, setting := range body.SafetySettings {
						if setting.Threshold == "" || setting.Threshold != test.wantThresholds[setting.Category] {
							t.Errorf("unexpected safety setting %#v", setting)
						}
					}
					if body.Reasoning != nil || body.GenerationConfig.ThinkingConfig.ThinkingBudget != 960 {
						t.Errorf("reasoning did not reach native thinkingConfig: %#v", body)
					}
					w.Header().Set("Request-Id", "gemini-request")
					const completion = `{"responseId":"response","candidates":[{"content":{"parts":[{"text":"hello"}]},"finishReason":"STOP"}]}`
					if r.URL.Query().Get("alt") == "sse" {
						w.Header().Set("Content-Type", "text/event-stream")
						_, _ = io.WriteString(w, "data: "+completion+"\n\ndata: [DONE]\n\n")
						return
					}
					_, _ = io.WriteString(w, completion)
				case "/v1beta/models/embed:batchEmbedContents":
					_, _ = io.WriteString(w, `{"embeddings":[{"values":[0.5]},{"values":[1]}]}`)
				default:
					t.Errorf("unexpected upstream URL %s", r.URL)
					http.NotFound(w, r)
				}
			}))
			defer upstream.Close()
			gateway, err := New(Config{Providers: []ProviderConfig{{
				ID: "google", Prefix: "gem", Type: "gemini", BaseURL: upstream.URL + "/v1beta", Enabled: true,
				APIKeyEnv: "TEST_GATEWAY_GEMINI_KEY", Headers: map[string]string{"X-Configured": "configured"}, Body: test.body,
				ForwardHeaders: []string{"X-Forwarded-Test", "X-Goog-Api-Key", "Authorization"},
			}}})
			if err != nil {
				t.Fatal(err)
			}
			defer gateway.Close()
			if gateway.routes["gem"].providerKind != "gemini" {
				t.Errorf("effective provider kind = %q", gateway.routes["gem"].providerKind)
			}
			models, err := gateway.Models(t.Context())
			if err != nil || len(models) != 2 || models[0].ID != "gem/backend" || models[1].ID != "gem/embed" || models[0].ContextLength != 123 || models[0].MaxOutputTokens != 45 || models[0].Capabilities == nil || models[0].Capabilities.Reasoning == nil || models[0].Capabilities.Reasoning.DefaultEffort != "medium" || discoveryCalls.Load() != 1 {
				t.Fatalf("discovery calls = %d, models = %#v, err = %v", discoveryCalls.Load(), models, err)
			}
			post := func(path, body string) *httptest.ResponseRecorder {
				t.Helper()
				r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
				r.Header.Set("X-Forwarded-Test", "caller")
				r.Header.Set("X-Goog-Api-Key", "ignored")
				r.Header.Set("Authorization", "ignored")
				w := httptest.NewRecorder()
				gateway.Handler().ServeHTTP(w, r)
				if w.Code != http.StatusOK {
					t.Fatalf("%s status = %d, body = %s", path, w.Code, w.Body)
				}
				return w
			}
			const chatPath = "/v1/chat/completions"
			baseChat := `{"model":"gem/models/backend","messages":[{"role":"user","content":"hi"}],"reasoning":{"max_tokens":960}` + test.requestOverride
			chat := post(chatPath, baseChat+"}")
			var completion llmprovider.ChatResponse
			if err := json.Unmarshal(chat.Body.Bytes(), &completion); err != nil || completion.Model != "gem/models/backend" || completion.Object != "chat.completion" || len(completion.Choices) != 1 || completion.Choices[0].Message.Content != "hello" || chat.Header().Get("Request-Id") != "gemini-request" {
				t.Fatalf("chat response = %s, err = %v", chat.Body, err)
			}
			stream := post(chatPath, baseChat+`,"stream":true}`)
			if stream.Header().Get("Content-Type") != "text/event-stream" || stream.Header().Get("Request-Id") != "gemini-request" || !strings.Contains(stream.Body.String(), `"model":"gem/models/backend"`) || !strings.Contains(stream.Body.String(), `"content":"hello"`) || !strings.HasSuffix(stream.Body.String(), "data: [DONE]\n\n") {
				t.Fatalf("stream headers = %v, body = %s", stream.Header(), stream.Body)
			}
			embed := post("/v1/embeddings", `{"model":"gem/embed","input":["one","two"]}`)
			var embeddings llmprovider.EmbeddingResponse
			if err := json.Unmarshal(embed.Body.Bytes(), &embeddings); err != nil || embeddings.Model != "gem/embed" || embeddings.Object != "list" || len(embeddings.Data) != 2 || embeddings.Data[1].Index != 1 || embeddings.Data[1].Object != "embedding" {
				t.Fatalf("embedding response = %s, err = %v", embed.Body, err)
			}
		})
	}
}

func TestGeminiGatewayNormalizesStaticModels(t *testing.T) {
	const model = "gemini-2.5-flash"
	const externalModel = "gem/" + model
	const legacyModel = "gem/models/" + model
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1beta/models":
			_, _ = io.WriteString(w, `{"models":[{"name":"models/`+model+`","supportedGenerationMethods":["generateContent"],"thinking":true,"inputTokenLimit":123}]}`)
		case "/v1beta/models/" + model + ":generateContent":
			_, _ = io.WriteString(w, `{"candidates":[{"content":{"parts":[{"text":"hello"}]},"finishReason":"STOP"}]}`)
		default:
			t.Errorf("unexpected upstream URL %s", r.URL)
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()
	configuredModels := []string{"models/" + model}
	gw, err := New(Config{Providers: []ProviderConfig{{
		ID: "google", Type: "gemini", Prefix: "gem", Enabled: true, APIKey: "test-key", BaseURL: upstream.URL + "/v1beta",
		Models: configuredModels, ModelMetadata: map[string]llmprovider.ModelMetadata{"models/" + model: {MaxOutputTokens: 45}},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	defer gw.Close()
	if configuredModels[0] != "models/"+model {
		t.Fatalf("gateway mutated configured models: %v", configuredModels)
	}
	handler := gw.Handler()
	get := func(path string, target any) {
		t.Helper()
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if err := json.Unmarshal(w.Body.Bytes(), target); w.Code != http.StatusOK || err != nil {
			t.Fatalf("GET %s = %d %s, decode error = %v", path, w.Code, w.Body, err)
		}
	}
	var list struct{ Data []llmprovider.Model }
	get("/v1/models", &list)
	if len(list.Data) != 1 || list.Data[0].ID != externalModel || list.Data[0].ContextLength != 123 || list.Data[0].MaxOutputTokens != 45 ||
		list.Data[0].Capabilities == nil || list.Data[0].Capabilities.Reasoning == nil {
		t.Fatalf("models = %#v", list.Data)
	}
	for _, id := range []string{externalModel, legacyModel} {
		var detail llmprovider.Model
		get("/v1/models/"+id, &detail)
		if detail.ID != externalModel {
			t.Errorf("GET %s model = %q, want %q", id, detail.ID, externalModel)
		}
	}
	for _, test := range []struct {
		id   string
		code int
	}{
		{externalModel, http.StatusOK},
		{legacyModel, http.StatusOK},
		{"gem/models/disallowed", http.StatusBadRequest},
	} {
		body := strings.NewReader(`{"model":"` + test.id + `","messages":[{"role":"user","content":"hi"}]}`)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/v1/chat/completions", body))
		if w.Code != test.code {
			t.Errorf("chat for %s = %d %s, want %d", test.id, w.Code, w.Body, test.code)
		}
	}
}

func TestGeminiGatewayRequiresConfiguredKey(t *testing.T) {
	t.Setenv("GEMINI_API_KEY", "should-not-be-used-by-gateway")
	t.Setenv("TEST_EMPTY_GATEWAY_GEMINI_KEY", "")
	config := ProviderConfig{ID: "gemini", Type: "gemini", Kind: "gemini", Enabled: true}
	if err := config.validate(); err == nil || !strings.Contains(err.Error(), "requires api_key or api_key_env") {
		t.Fatalf("missing key validation = %v", err)
	}
	config.APIKey = "configured"
	if err := config.validate(); err != nil {
		t.Fatalf("explicit key validation = %v", err)
	}
	config.APIKey = ""
	config.APIKeyEnv = "TEST_EMPTY_GATEWAY_GEMINI_KEY"
	if _, err := buildProvider(config); err == nil || !strings.Contains(err.Error(), "TEST_EMPTY_GATEWAY_GEMINI_KEY is empty") {
		t.Fatalf("empty environment key error = %v", err)
	}
}

func TestChatStreamUsageDefaults(t *testing.T) {
	for _, tc := range []struct {
		name                        string
		configured, requested, want string
	}{
		{"default", "", "", `{"include_usage":true}`},
		{"other fields", "", `{"include_obfuscation":false}`, `{"include_obfuscation":false,"include_usage":true}`},
		{"opt out", "", `{"include_usage":false}`, `{"include_usage":false}`},
		{"provider opt out", `{"include_usage":false}`, "", `{"include_usage":false}`},
		{"override", `{"include_usage":false,"other":true}`, `{"include_usage":true}`, `{"include_usage":true,"other":true}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == "GET" {
					io.WriteString(w, `{"data":[{"id":"demo"}]}`)
					return
				}
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
				}
				got, _ := json.Marshal(body["stream_options"])
				if string(got) != tc.want {
					t.Errorf("upstream stream_options = %s, want %s", got, tc.want)
				}
				w.Header().Set("Content-Type", "text/event-stream")
				io.WriteString(w, "data: [DONE]\n\n")
			}))
			defer upstream.Close()
			p := ProviderConfig{ID: "test", Type: "openrouter", Enabled: true, BaseURL: upstream.URL, APIKey: "test"}
			if tc.configured != "" {
				if err := json.Unmarshal([]byte(`{"stream_options":`+tc.configured+`}`), &p.Body); err != nil {
					t.Fatal(err)
				}
			}
			gw, err := New(Config{Providers: []ProviderConfig{p}})
			if err != nil {
				t.Fatal(err)
			}
			defer gw.Close()
			body := `{"model":"test/demo","stream":true,"messages":[{"role":"user","content":"hello"}]`
			if tc.requested != "" {
				body += `,"stream_options":` + tc.requested
			}
			rec := httptest.NewRecorder()
			gw.InferenceHandler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body+"}")))
			if rec.Code != 200 || !strings.Contains(rec.Body.String(), "[DONE]") {
				t.Fatalf("stream failed: %d %s", rec.Code, rec.Body)
			}
			if tc.configured != "" {
				got, _ := json.Marshal(p.Body["stream_options"])
				if string(got) != tc.configured {
					t.Fatalf("mutated config: %s", got)
				}
			}
		})
	}
}

func TestStreamingPreservesPrefixedModelAndProviderConversationID(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method == http.MethodGet {
			_, _ = io.WriteString(writer, `{"object":"list","data":[{"id":"backend"}]}`)
			return
		}
		var body map[string]any
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if cacheKey, _ := body["prompt_cache_key"].(string); !strings.HasPrefix(cacheKey, gatewayCacheConversationPrefix) {
			t.Errorf("prompt cache key = %#v", body["prompt_cache_key"])
		}
		writer.Header().Set("Content-Type", "text/event-stream")
		writer.Header().Set("X-OpenRouter-Cache-Status", "MISS")
		_, _ = io.WriteString(writer, "data: {\"id\":\"chat_1\",\"object\":\"chat.completion.chunk\",\"model\":\"backend\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"hello\"}}]}\n\n")
		_, _ = io.WriteString(writer, "data: {\"id\":\"chat_1\",\"object\":\"chat.completion.chunk\",\"model\":\"backend\",\"conversation_id\":\"provider-stream\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\" \"}}]}\n\n")
		_, _ = io.WriteString(writer, "data: {\"id\":\"chat_1\",\"object\":\"chat.completion.chunk\",\"model\":\"backend\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"world\"}}]}\n\n")
		_, _ = io.WriteString(writer, "data: [DONE]\n\n")
	}))
	defer upstream.Close()
	gateway, err := New(Config{Providers: []ProviderConfig{{
		ID: "local", Type: "openai-compatible", Enabled: true, BaseURL: upstream.URL,
		Models: []string{"backend"},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	defer gateway.Close()
	server := httptest.NewServer(gateway.Handler())
	defer server.Close()
	response, err := http.Post(server.URL+"/v1/chat/completions", "application/json",
		bytes.NewBufferString(`{"model":"local/backend","stream":true,"messages":[{"role":"user","content":"hello"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.Header.Get("X-OpenRouter-Cache-Status") != "MISS" {
		t.Fatalf("stream cache status = %q", response.Header.Get("X-OpenRouter-Cache-Status"))
	}
	data, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(data), `"model":"local/backend"`) != 3 ||
		strings.Count(string(data), `"conversation_id":"`+gatewayCacheConversationPrefix) != 1 ||
		strings.Count(string(data), `"conversation_id":"provider-stream"`) != 2 ||
		!strings.Contains(string(data), "data: [DONE]") {
		t.Fatalf("stream = %s", data)
	}
}

func TestChatProviderConversationTakesPrecedenceOverCacheAffinity(t *testing.T) {
	type upstreamRequest struct {
		conversationID string
		cacheKey       string
	}
	upstreamRequests := make(chan upstreamRequest, 2)
	upstream := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/v1/models":
			_, _ = io.WriteString(writer, `{"object":"list","data":[{"id":"backend"}]}`)
		case "/v1/chat/completions":
			var body map[string]any
			if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			conversationID, _ := body["conversation_id"].(string)
			if strings.HasPrefix(conversationID, gatewayCacheConversationPrefix) {
				t.Errorf("Gateway cache ID leaked as upstream conversation_id: %#v", body)
			}
			cacheKey, _ := body["prompt_cache_key"].(string)
			upstreamRequests <- upstreamRequest{conversationID: conversationID, cacheKey: cacheKey}
			_, _ = io.WriteString(writer, `{"id":"chat_1","model":"backend","conversation_id":"provider-generated","choices":[{"index":0,"message":{"role":"assistant","content":"ok"}}]}`)
		default:
			http.NotFound(writer, request)
		}
	}))
	defer upstream.Close()
	gateway, err := New(Config{Providers: []ProviderConfig{{
		ID: "openai", Type: "openai-compatible", Enabled: true, BaseURL: upstream.URL + "/v1",
	}}})
	if err != nil {
		t.Fatal(err)
	}
	defer gateway.Close()
	server := httptest.NewServer(gateway.Handler())
	defer server.Close()

	call := func(conversationID string) string {
		body := map[string]any{
			"model": "openai/backend", "messages": []any{map[string]any{"role": "user", "content": "hello"}},
		}
		if conversationID != "" {
			body["conversation_id"] = conversationID
		}
		encoded, _ := json.Marshal(body)
		response, requestErr := http.Post(server.URL+"/v1/chat/completions", "application/json", bytes.NewReader(encoded))
		if requestErr != nil {
			t.Fatal(requestErr)
		}
		defer response.Body.Close()
		var completion struct {
			ConversationID string `json:"conversation_id"`
		}
		if decodeErr := json.NewDecoder(response.Body).Decode(&completion); decodeErr != nil {
			t.Fatal(decodeErr)
		}
		return completion.ConversationID
	}

	firstID := call("")
	if firstID != "provider-generated" {
		t.Fatalf("first conversation ID = %q", firstID)
	}
	secondID := call(firstID)
	if secondID != firstID {
		t.Fatalf("second conversation ID = %q, want %q", secondID, firstID)
	}
	firstRequest, secondRequest := <-upstreamRequests, <-upstreamRequests
	if firstRequest.conversationID != "" || !strings.HasPrefix(firstRequest.cacheKey, gatewayCacheConversationPrefix) {
		t.Fatalf("first upstream request = %#v", firstRequest)
	}
	if secondRequest.conversationID != firstID || secondRequest.cacheKey != firstID {
		t.Fatalf("second upstream request = %#v; want conversation/cache key %q", secondRequest, firstID)
	}
}

func TestAnthropicAutomaticCacheConversationPersistsAcrossRequests(t *testing.T) {
	cacheControls := make(chan map[string]any, 2)
	upstream := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/v1/models":
			_, _ = io.WriteString(writer, `{"data":[{"id":"backend","type":"model","created_at":"2026-01-01T00:00:00Z"}],"has_more":false}`)
		case "/v1/messages":
			var body map[string]any
			if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			if _, leaked := body["conversation_id"]; leaked {
				t.Errorf("Gateway lifecycle ID leaked to Anthropic: %#v", body)
			}
			cacheControl, _ := body["cache_control"].(map[string]any)
			cacheControls <- cacheControl
			_, _ = io.WriteString(writer, `{"id":"msg_1","type":"message","role":"assistant","model":"backend","content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn","usage":{"input_tokens":10,"output_tokens":1,"cache_creation_input_tokens":1200,"cache_read_input_tokens":0}}`)
		default:
			http.NotFound(writer, request)
		}
	}))
	defer upstream.Close()

	gateway, err := New(Config{Providers: []ProviderConfig{{
		ID: "claude", Type: "anthropic", Enabled: true, BaseURL: upstream.URL + "/v1", APIKey: "secret",
	}}})
	if err != nil {
		t.Fatal(err)
	}
	defer gateway.Close()
	server := httptest.NewServer(gateway.Handler())
	defer server.Close()

	call := func(conversationID string) string {
		body := map[string]any{
			"model": "claude/backend", "messages": []any{map[string]any{"role": "user", "content": "hello"}},
		}
		if conversationID != "" {
			body["conversation_id"] = conversationID
		}
		encoded, _ := json.Marshal(body)
		response, requestErr := http.Post(server.URL+"/v1/chat/completions", "application/json", bytes.NewReader(encoded))
		if requestErr != nil {
			t.Fatal(requestErr)
		}
		defer response.Body.Close()
		var completion struct {
			ConversationID string `json:"conversation_id"`
		}
		if decodeErr := json.NewDecoder(response.Body).Decode(&completion); decodeErr != nil {
			t.Fatal(decodeErr)
		}
		return completion.ConversationID
	}

	firstID := call("")
	if !strings.HasPrefix(firstID, gatewayCacheConversationPrefix) {
		t.Fatalf("first conversation ID = %q", firstID)
	}
	if secondID := call(firstID); secondID != firstID {
		t.Fatalf("second conversation ID = %q, want %q", secondID, firstID)
	}
	for index := 0; index < 2; index++ {
		cacheControl := <-cacheControls
		if cacheControl["type"] != "ephemeral" {
			t.Fatalf("request %d cache control = %#v", index+1, cacheControl)
		}
	}
}

func TestAnthropicCouncilCachePolicyReachesNativeMessages(t *testing.T) {
	for _, providerDefault := range []bool{false, true} {
		upstreamRequests := make(chan map[string]any, 3)
		upstream := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			switch request.URL.Path {
			case "/v1/models":
				_, _ = io.WriteString(writer, `{"data":[{"id":"backend","type":"model"}],"has_more":false}`)
			case "/v1/messages":
				var body map[string]any
				if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
					t.Error(err)
				}
				upstreamRequests <- body
				_, _ = io.WriteString(writer, `{"id":"msg_1","type":"message","role":"assistant","model":"backend","content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn","usage":{"input_tokens":10,"output_tokens":1}}`)
			default:
				http.NotFound(writer, request)
			}
		}))
		config := ProviderConfig{ID: "claude", Type: "anthropic", Enabled: true, BaseURL: upstream.URL + "/v1", APIKey: "secret"}
		if providerDefault {
			config.Body = map[string]any{"cache_control": map[string]any{"type": "ephemeral"}}
		}
		gateway, err := New(Config{Providers: []ProviderConfig{config}})
		if err != nil {
			t.Fatal(err)
		}
		server := httptest.NewServer(gateway.Handler())
		for _, policy := range []string{AnthropicCacheOneHour, AnthropicCacheOff} {
			body, _ := json.Marshal(map[string]any{
				"model": "claude/backend", "messages": []any{map[string]any{"role": "user", "content": "hello"}},
				AnthropicCacheField: policy,
			})
			response, err := http.Post(server.URL+"/v1/chat/completions", "application/json", bytes.NewReader(body))
			if err != nil {
				t.Fatal(err)
			}
			_ = response.Body.Close()
			if response.StatusCode != http.StatusOK {
				t.Fatalf("policy %q with provider default %t: status = %d", policy, providerDefault, response.StatusCode)
			}
			upstreamBody := <-upstreamRequests
			if _, leaked := upstreamBody[AnthropicCacheField]; leaked {
				t.Fatalf("Gateway extension leaked upstream: %#v", upstreamBody)
			}
			controlValue, present := upstreamBody["cache_control"]
			control, valid := controlValue.(map[string]any)
			if policy == AnthropicCacheOff && present || policy == AnthropicCacheOneHour && (!valid || control["type"] != "ephemeral" || control["ttl"] != "1h") {
				t.Fatalf("policy %q with provider default %t: cache control = %#v", policy, providerDefault, upstreamBody["cache_control"])
			}
		}
		server.Close()
		_ = gateway.Close()
		upstream.Close()
	}
}

func TestLoadConfigExpandsEnvironment(t *testing.T) {
	t.Setenv("TEST_GATEWAY_API_KEY", "expanded-secret")
	t.Setenv("TEST_CACHE_KEY", "tenant:cache-v1")
	file, err := os.CreateTemp(t.TempDir(), "config-*.json")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.WriteString(file, `{"listen":":8080","providers":[{"id":"local","type":"openai-compatible","enabled":true,"base_url":"http://localhost","api_key":"${TEST_GATEWAY_API_KEY}","body":{"prompt_cache_key":"${TEST_CACHE_KEY}","nested":{"value":"${TEST_CACHE_KEY}"}},"model_metadata":{"test-model":{"context_length":123456,"max_output_tokens":8192,"capabilities":{"reasoning":{"supported":true,"control":"effort","supported_efforts":["low","high"],"default_effort":"high"}}}}}]}`)
	_ = file.Close()
	config, err := LoadConfig(file.Name())
	if err != nil {
		t.Fatal(err)
	}
	if config.Providers[0].APIKey != "expanded-secret" {
		t.Fatalf("api key = %q", config.Providers[0].APIKey)
	}
	if config.Providers[0].Body["prompt_cache_key"] != "tenant:cache-v1" ||
		config.Providers[0].Body["nested"].(map[string]any)["value"] != "tenant:cache-v1" {
		t.Fatalf("expanded body = %#v", config.Providers[0].Body)
	}
	metadata := config.Providers[0].ModelMetadata["test-model"]
	reasoning := metadata.Capabilities.Reasoning
	if metadata.ContextLength != 123456 || metadata.MaxOutputTokens != 8192 ||
		reasoning.DefaultEffort != "high" ||
		!slices.Equal(reasoning.SupportedEfforts, []string{"low", "high"}) {
		t.Fatalf("model metadata = %#v", metadata)
	}
}

func TestLoadConfigDecodesCodexMinimalOverrides(t *testing.T) {
	t.Setenv("TEST_CODEX_CWD", `C:\workspace`)
	file, err := os.CreateTemp(t.TempDir(), "config-*.json")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.WriteString(file, `{"providers":[{"id":"codex-minimal","type":"codex-app-server","enabled":true,"codex":{"minimal":true,"thread_start":{"cwd":"${TEST_CODEX_CWD}","config":{"include_environment_context":true}}}}]}`)
	_ = file.Close()
	config, err := LoadConfig(file.Name())
	if err != nil {
		t.Fatal(err)
	}
	codexConfig := config.Providers[0].Codex
	if codexConfig.Minimal == nil || !*codexConfig.Minimal {
		t.Fatal("minimal was not decoded")
	}
	if codexConfig.ThreadStart["cwd"] != `C:\workspace` {
		t.Fatalf("thread_start cwd = %#v", codexConfig.ThreadStart["cwd"])
	}
	threadConfig := codexConfig.ThreadStart["config"].(map[string]any)
	if threadConfig["include_environment_context"] != true {
		t.Fatalf("thread_start config = %#v", threadConfig)
	}
}

func TestCodexConversationCacheConfigValidation(t *testing.T) {
	base := ProviderConfig{ID: "codex", Type: "codex", Enabled: true}
	if err := base.validate(); err != nil {
		t.Fatalf("default in-memory cache config: %v", err)
	}

	redisConfig := base
	redisConfig.Codex.ConversationCache = CodexConversationCacheConfig{
		Type: "redis", TTL: "30m",
		Redis: CodexRedisConfig{Addresses: []string{"127.0.0.1:6379"}},
	}
	if err := redisConfig.validate(); err != nil {
		t.Fatalf("Redis cache config: %v", err)
	}

	invalid := base
	invalid.Codex.ConversationCache.Type = "disk"
	if err := invalid.validate(); err == nil {
		t.Fatal("expected unsupported cache type error")
	}
	invalid = base
	invalid.Codex.ConversationCache.Type = "redis"
	if err := invalid.validate(); err == nil {
		t.Fatal("expected missing Redis addresses error")
	}
	invalid = base
	invalid.Codex.ConversationCache.TTL = "never"
	if err := invalid.validate(); err == nil {
		t.Fatal("expected invalid cache ttl error")
	}
}

func TestReasoningCapabilityConfigValidation(t *testing.T) {
	valid := ProviderConfig{
		ID: "local", Type: "openai-compatible", Enabled: true, BaseURL: "http://localhost",
		ModelMetadata: map[string]llmprovider.ModelMetadata{"model": {
			Capabilities: &llmprovider.ModelCapabilities{Reasoning: &llmprovider.ReasoningCapabilities{
				Supported: true, Control: llmprovider.ReasoningControlEffort,
				SupportedEfforts: []string{"low", "high"}, DefaultEffort: "high",
			}},
		}},
	}
	if err := valid.validate(); err != nil {
		t.Fatalf("valid reasoning metadata: %v", err)
	}

	invalid := valid
	invalid.ModelMetadata = cloneModelMetadata(valid.ModelMetadata)
	invalid.ModelMetadata["model"].Capabilities.Reasoning.Control = llmprovider.ReasoningControlToggle
	if err := invalid.validate(); err == nil {
		t.Fatal("expected toggle-with-efforts validation error")
	}

	invalid = valid
	invalid.ModelMetadata = cloneModelMetadata(valid.ModelMetadata)
	invalid.ModelMetadata["model"].Capabilities.Reasoning.Control = llmprovider.ReasoningControlTokenBudget
	invalid.ModelMetadata["model"].Capabilities.Reasoning.SupportedEfforts = nil
	invalid.ModelMetadata["model"].Capabilities.Reasoning.DefaultEffort = ""
	if err := invalid.validate(); err == nil {
		t.Fatal("expected token-budget-without-max-tokens validation error")
	}
}

func TestRejectsUnknownPrefix(t *testing.T) {
	gateway, err := New(Config{Providers: []ProviderConfig{{
		ID: "local", Type: "openai-compatible", Enabled: true, BaseURL: "http://localhost",
		Models: []string{"model"},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	defer gateway.Close()
	request := httptest.NewRequest(http.MethodPost, "/v1/chat/completions",
		strings.NewReader(`{"model":"missing/model","messages":[{"role":"user","content":"hi"}]}`))
	response := httptest.NewRecorder()
	gateway.Handler().ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
}

func TestLocalEmbeddingModelDiscoveryAndRouting(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/v1/models":
			_, _ = io.WriteString(writer, `{"object":"list","data":[{"id":"chat-model"},{"id":"text-embedding-local"}]}`)
		case "/v1/embeddings":
			var body map[string]any
			if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			if body["model"] != "text-embedding-local" || body["encoding_format"] != "base64" || body["dimensions"] != float64(768) {
				t.Errorf("embedding body = %#v", body)
			}
			input, ok := body["input"].([]any)
			if !ok || len(input) != 2 || input[0] != "hello" {
				t.Errorf("embedding input = %#v", body["input"])
			}
			_, _ = io.WriteString(writer, `{"object":"list","data":[{"object":"embedding","embedding":"AAAA","index":0}],"model":"text-embedding-local","usage":{"prompt_tokens":2,"total_tokens":2},"backend_extension":{"cached":true}}`)
		default:
			http.NotFound(writer, request)
		}
	}))
	defer upstream.Close()

	gateway, err := New(Config{Providers: []ProviderConfig{{
		ID: "lmstudio", Type: "openai-compatible", Prefix: "local", Enabled: true,
		BaseURL: upstream.URL + "/v1",
	}}})
	if err != nil {
		t.Fatal(err)
	}
	defer gateway.Close()
	server := httptest.NewServer(gateway.Handler())
	defer server.Close()

	modelResponse, err := http.Get(server.URL + "/v1/models")
	if err != nil {
		t.Fatal(err)
	}
	defer modelResponse.Body.Close()
	var listed struct {
		Data []llmprovider.Model `json:"data"`
	}
	if err := json.NewDecoder(modelResponse.Body).Decode(&listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Data) != 2 || listed.Data[1].ID != "local/text-embedding-local" {
		t.Fatalf("models = %#v", listed.Data)
	}

	embeddingResponse, err := http.Post(server.URL+"/v1/embeddings", "application/json", strings.NewReader(
		`{"model":"local/text-embedding-local","input":["hello","world"],"encoding_format":"base64","dimensions":768}`))
	if err != nil {
		t.Fatal(err)
	}
	defer embeddingResponse.Body.Close()
	var result map[string]any
	if err := json.NewDecoder(embeddingResponse.Body).Decode(&result); err != nil {
		t.Fatal(err)
	}
	if embeddingResponse.StatusCode != http.StatusOK || result["model"] != "local/text-embedding-local" {
		t.Fatalf("status=%d result=%#v", embeddingResponse.StatusCode, result)
	}
	if result["backend_extension"].(map[string]any)["cached"] != true {
		t.Fatalf("extension was not preserved: %#v", result)
	}
}

func TestNativeResponsesRoutingAndChatWirePreservation(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/v1/models":
			_, _ = io.WriteString(writer, `{"data":[{"id":"model"}]}`)
		case "/v1/responses":
			var body map[string]any
			if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			if body["model"] != "model" || body["input"] != "hello" {
				t.Errorf("responses body = %#v", body)
			}
			if body["stream"] == true {
				writer.Header().Set("Content-Type", "text/event-stream")
				_, _ = io.WriteString(writer, "event: response.created\ndata: {\"type\":\"response.created\",\"response\":{\"id\":\"resp_1\",\"model\":\"model\",\"status\":\"in_progress\"}}\n\n")
				_, _ = io.WriteString(writer, "event: response.completed\ndata: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_1\",\"model\":\"model\",\"status\":\"completed\"}}\n\n")
				return
			}
			_, _ = io.WriteString(writer, `{"id":"resp_1","object":"response","model":"model","status":"completed","output":[],"vendor_field":"kept"}`)
		case "/v1/chat/completions":
			_, _ = io.WriteString(writer, `{"id":"chat_1","object":"chat.completion","model":"model","choices":[{"index":0,"message":{"role":"assistant","content":"ok","refusal":null,"annotations":[{"type":"url_citation"}]},"finish_reason":"stop","logprobs":{"content":[]}}],"system_fingerprint":"fp_test","service_tier":"default"}`)
		default:
			http.NotFound(writer, request)
		}
	}))
	defer upstream.Close()
	gateway, err := New(Config{Providers: []ProviderConfig{{
		ID: "local", Type: "openai-compatible", Enabled: true, BaseURL: upstream.URL + "/v1",
	}}})
	if err != nil {
		t.Fatal(err)
	}
	defer gateway.Close()
	server := httptest.NewServer(gateway.Handler())
	defer server.Close()

	response, err := http.Post(server.URL+"/v1/responses", "application/json", strings.NewReader(`{"model":"local/model","input":"hello"}`))
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(response.Body)
	_ = response.Body.Close()
	if response.StatusCode != http.StatusOK || !strings.Contains(string(data), `"model":"local/model"`) || !strings.Contains(string(data), `"vendor_field":"kept"`) {
		t.Fatalf("responses status=%d body=%s", response.StatusCode, data)
	}

	streamResponse, err := http.Post(server.URL+"/v1/responses", "application/json", strings.NewReader(`{"model":"local/model","input":"hello","stream":true}`))
	if err != nil {
		t.Fatal(err)
	}
	streamData, _ := io.ReadAll(streamResponse.Body)
	_ = streamResponse.Body.Close()
	if !strings.Contains(string(streamData), "event: response.created") || strings.Count(string(streamData), `"model":"local/model"`) != 2 {
		t.Fatalf("responses stream = %s", streamData)
	}

	chatResponse, err := http.Post(server.URL+"/v1/chat/completions", "application/json", strings.NewReader(`{"model":"local/model","messages":[{"role":"user","content":"hello"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	chatData, _ := io.ReadAll(chatResponse.Body)
	_ = chatResponse.Body.Close()
	for _, expected := range []string{`"system_fingerprint":"fp_test"`, `"service_tier":"default"`, `"annotations"`, `"logprobs"`, `"model":"local/model"`} {
		if !strings.Contains(string(chatData), expected) {
			t.Fatalf("chat response lost %s: %s", expected, chatData)
		}
	}
}

func TestResponsesChatAdapterCommonSubset(t *testing.T) {
	decoded := responseRequest{
		Model: "codex/model", Instructions: "be concise", Input: []any{
			map[string]any{"role": "user", "content": []any{map[string]any{"type": "input_text", "text": "hello"}}},
			map[string]any{"type": "function_call_output", "call_id": "call_1", "output": "done"},
		},
		Tools:      []map[string]any{{"type": "function", "name": "lookup", "description": "Lookup", "parameters": map[string]any{"type": "object"}}},
		ToolChoice: map[string]any{"type": "function", "name": "lookup"},
		Reasoning:  &responseReasoning{Effort: "high"},
	}
	chat, err := responseToChat(decoded)
	if err != nil {
		t.Fatal(err)
	}
	if len(chat.Messages) != 3 || chat.Messages[0].Role != llmprovider.RoleDeveloper || chat.Messages[1].Content != "hello" || chat.Messages[2].ToolCallID != "call_1" {
		t.Fatalf("messages = %#v", chat.Messages)
	}
	if len(chat.Tools) != 1 || chat.Tools[0].Function.Name != "lookup" {
		t.Fatalf("tools = %#v", chat.Tools)
	}
	if chat.ReasoningEffort != "high" {
		t.Fatalf("reasoning effort = %q", chat.ReasoningEffort)
	}
	choice := chat.ToolChoice.(map[string]any)
	if choice["function"].(map[string]string)["name"] != "lookup" {
		t.Fatalf("tool choice = %#v", chat.ToolChoice)
	}
}

func TestResponsesNativeRequirementRejectsChatAdapter(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/models" && request.URL.Path != "/v1/models" {
			t.Errorf("unexpected adapted upstream request: %s", request.URL.Path)
		}
	}))
	defer upstream.Close()
	gateway, err := New(Config{Providers: []ProviderConfig{{
		ID: "claude", Type: "anthropic", Enabled: true, BaseURL: upstream.URL, APIKey: "test", Models: []string{"model"},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = gateway.Close() })
	request := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(`{"model":"claude/model","input":"hello"}`))
	request.Header.Set("X-Q-Require-Native-Responses", "true")
	response := httptest.NewRecorder()
	gateway.Handler().ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "does not support native Responses") {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
}

func TestResponsesChatAdapterPreservesImages(t *testing.T) {
	const imageURL = "data:image/png;base64,aW1hZ2U="
	chat, err := responseToChat(responseRequest{Input: []any{map[string]any{
		"role": "user", "content": []any{
			map[string]any{"type": "input_text", "text": "inspect "},
			map[string]any{"type": "input_image", "image_url": imageURL, "detail": "high"},
			map[string]any{"type": "input_text", "text": "this"},
		},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	message := chat.Messages[0]
	if len(message.ContentParts) != 3 {
		t.Fatalf("image message = %#v", message)
	}
	image := message.ContentParts[1]["image_url"].(map[string]any)
	if message.TextContent() != "inspect this" || message.ContentParts[1]["type"] != "image_url" ||
		image["url"] != imageURL || image["detail"] != "high" {
		t.Fatalf("image message = %#v", message)
	}
	if _, err := responseToChat(responseRequest{Input: []any{map[string]any{
		"role": "user", "content": []any{map[string]any{"type": "input_image"}},
	}}}); err == nil {
		t.Fatal("input_image without image_url or file_id was accepted")
	}
}

func TestDecodeChatRequestReasoningEffort(t *testing.T) {
	request, stream, err := decodeChatRequest(strings.NewReader(
		`{"model":"codex/model","messages":[{"role":"user","content":"hello"}],"reasoning_effort":"high","reasoning":{"enabled":true}}`,
	))
	if err != nil {
		t.Fatal(err)
	}
	if stream || request.ReasoningEffort != "high" {
		t.Fatalf("stream=%v reasoning effort=%q", stream, request.ReasoningEffort)
	}
	if _, duplicate := request.Extra["reasoning_effort"]; duplicate {
		t.Fatalf("reasoning_effort was also retained as an extension: %#v", request.Extra)
	}
	if request.Extra["reasoning"].(map[string]any)["enabled"] != true {
		t.Fatalf("reasoning extension = %#v", request.Extra["reasoning"])
	}
}

func TestGatewayPreservesOpenAIErrorEnvelope(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(writer, `{"error":{"message":"slow down","type":"rate_limit_error","code":"rate_limit_exceeded"}}`)
	}))
	defer upstream.Close()
	gateway, err := New(Config{Providers: []ProviderConfig{{
		ID: "local", Type: "openai-compatible", Enabled: true, BaseURL: upstream.URL, Models: []string{"model"},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	defer gateway.Close()
	request := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(
		`{"model":"local/model","messages":[{"role":"user","content":"hello"}]}`))
	response := httptest.NewRecorder()
	gateway.Handler().ServeHTTP(response, request)
	var envelope struct {
		Error struct {
			Message string `json:"message"`
			Type    string `json:"type"`
			Code    string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	if response.Code != http.StatusTooManyRequests || envelope.Error.Message != "slow down" ||
		envelope.Error.Type != "rate_limit_error" || envelope.Error.Code != "rate_limit_exceeded" {
		t.Fatalf("status=%d envelope=%#v", response.Code, envelope)
	}
}

func TestModelFilterRegex(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/v1/models" {
			http.NotFound(writer, request)
			return
		}
		_, _ = io.WriteString(writer, `{"object":"list","data":[{"id":"gpt-4o"},{"id":"gpt-4o-mini"},{"id":"dall-e-3"},{"id":"tts-1"}]}`)
	}))
	defer upstream.Close()

	gw, err := New(Config{Providers: []ProviderConfig{{
		ID:               "openai",
		Type:             "openai-compatible",
		Prefix:           "openai",
		Enabled:          true,
		BaseURL:          upstream.URL + "/v1",
		ModelFilterRegex: `^gpt-4o`,
	}}})
	if err != nil {
		t.Fatalf("gateway.New: %v", err)
	}
	defer gw.Close()

	listed, err := gw.Models(context.Background())
	if err != nil {
		t.Fatalf("gw.Models: %v", err)
	}
	if len(listed) != 2 || listed[0].ID != "openai/gpt-4o" || listed[1].ID != "openai/gpt-4o-mini" {
		t.Fatalf("expected only regex-matched models, got %#v", listed)
	}

	_, err = New(Config{Providers: []ProviderConfig{{
		ID:               "bad",
		Type:             "openai-compatible",
		Enabled:          true,
		BaseURL:          upstream.URL + "/v1",
		ModelFilterRegex: "[unclosed",
	}}})
	if err == nil {
		t.Fatal("expected invalid model_filter_regex error")
	}
}

func TestCodexCommandPreservesDefaultArgs(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "main.go")
	bin := filepath.Join(dir, "fake-codex")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	code := `package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"slices"
)

func main() {
	if !slices.Equal(os.Args[1:], []string{"app-server", "--listen", "stdio://"}) {
		os.Exit(2)
	}
	sc := bufio.NewScanner(os.Stdin)
	for sc.Scan() {
		var msg struct {
			ID     json.RawMessage ` + "`json:\"id\"`" + `
			Method string          ` + "`json:\"method\"`" + `
		}
		if err := json.Unmarshal(sc.Bytes(), &msg); err != nil || msg.Method == "" {
			continue
		}
		switch msg.Method {
		case "initialize":
			fmt.Printf("{\"id\":%s,\"result\":{}}\n", string(msg.ID))
		case "model/list":
			fmt.Printf("{\"id\":%s,\"result\":{\"data\":[{\"id\":\"gpt-5.4\",\"model\":\"gpt-5.4\"}]}}\n", string(msg.ID))
		}
	}
}
`
	if err := os.WriteFile(src, []byte(code), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("go", "build", "-o", bin, src).CombinedOutput(); err != nil {
		t.Fatalf("build fake codex: %v\n%s", err, out)
	}

	gw, err := New(Config{Providers: []ProviderConfig{{
		ID:      "codex",
		Type:    "codex",
		Prefix:  "codex",
		Enabled: true,
		Codex:   CodexConfig{Command: bin},
	}}})
	if err != nil {
		t.Fatalf("gateway.New: %v", err)
	}
	defer gw.Close()

	models, err := gw.Models(context.Background())
	if err != nil {
		t.Fatalf("gw.Models: %v", err)
	}
	if len(models) != 1 || models[0].ID != "codex/gpt-5.4" {
		t.Fatalf("expected [codex/gpt-5.4], got %#v", models)
	}
}

func TestModelBehaviorSamplingAndOutputTokenField(t *testing.T) {
	var captured map[string]any
	upstream := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/v1/models":
			_, _ = io.WriteString(writer, `{"object":"list","data":[{"id":"legacy-model"}]}`)
		case "/v1/chat/completions":
			if err := json.NewDecoder(request.Body).Decode(&captured); err != nil {
				t.Fatalf("decode chat request: %v", err)
			}
			_, _ = io.WriteString(writer, `{"id":"c1","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"ok"}}]}`)
		default:
			http.NotFound(writer, request)
		}
	}))
	defer upstream.Close()

	temp := 0.25
	topP := 0.9
	topK := 40
	minP := 0.05
	rep := 1.1
	pres := 0.5
	freq := -0.5

	gw, err := New(Config{
		Providers: []ProviderConfig{{
			ID:      "local",
			Type:    "openai-compatible",
			Prefix:  "local",
			Enabled: true,
			BaseURL: upstream.URL + "/v1",
		}},
		ModelBehaviors: map[string]ModelBehavior{
			"local/legacy-model": {
				OutputLimit:              2048,
				OutputTokenField:         "max_tokens",
				AllowMissingFinishReason: true,
				Sampling: &ModelSampling{
					Temperature:       &temp,
					TopP:              &topP,
					TopK:              &topK,
					MinP:              &minP,
					RepetitionPenalty: &rep,
					PresencePenalty:   &pres,
					FrequencyPenalty:  &freq,
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("gateway.New: %v", err)
	}
	defer gw.Close()

	resp, err := gw.Chat(context.Background(), llmprovider.ChatRequest{
		Model:    "local/legacy-model",
		Messages: []llmprovider.Message{{Role: llmprovider.RoleUser, Content: "hello"}},
	})
	if err != nil {
		t.Fatalf("gw.Chat: %v", err)
	}
	if resp.Choices[0].FinishReason != "stop" {
		t.Fatalf("expected missing finish_reason synthesized as stop, got %q", resp.Choices[0].FinishReason)
	}
	if _, hasCompletion := captured["max_completion_tokens"]; hasCompletion {
		t.Fatalf("did not expect max_completion_tokens when output_token_field=max_tokens: %#v", captured)
	}
	if captured["max_tokens"] != float64(2048) || captured["temperature"] != 0.25 || captured["top_p"] != 0.9 ||
		captured["top_k"] != float64(40) || captured["min_p"] != 0.05 || captured["repetition_penalty"] != 1.1 ||
		captured["presence_penalty"] != 0.5 || captured["frequency_penalty"] != -0.5 {
		t.Fatalf("unexpected captured payload: %#v", captured)
	}

	_, err = New(Config{
		Providers: []ProviderConfig{{ID: "local", Type: "openai-compatible", Enabled: true, BaseURL: upstream.URL + "/v1", Models: []string{"m"}}},
		ModelBehaviors: map[string]ModelBehavior{
			"local/m": {OutputTokenField: "bad_field"},
		},
	})
	if err == nil {
		t.Fatal("expected invalid output_token_field validation error")
	}
}
