package q3ui

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/snowmerak/q/v3/internal/q3"
	"github.com/snowmerak/q/v3/pkg/app/config"
	llm "github.com/snowmerak/q/v3/pkg/llm"
	"github.com/snowmerak/q/v3/pkg/llm/decisions"
	"github.com/snowmerak/q/v3/pkg/llm/gateway"
)

func TestLMStudioContextLengths(t *testing.T) {
	var length, reads atomic.Int32
	length.Store(65536)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer private" || r.Method != "GET" {
			t.Error("expected authenticated discovery")
		}
		switch r.URL.Path {
		case "/proxy/v1/models":
			fmt.Fprint(w, `{"data":[{"id":"org/chat","owned_by":"organization_owner"},{"id":"review"},{"id":"idle","max_context_length":262144}]}`)
		case "/proxy/api/v1/models":
			reads.Add(1)
			fmt.Fprintf(w, `{"models":[
				{"key":"org/chat","max_context_length":262144,"loaded_instances":[{"id":"alias","config":{"context_length":%d}}]},
				{"key":"org/review","loaded_instances":[{"id":"review","config":{"context_length":32768}},{"id":"review:2","config":{"context_length":8192}}]},
				{"key":"idle","max_context_length":262144,"loaded_instances":[]}]}`, length.Load())
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	s := fixture(t, nil)
	s.client = nil
	s.cfg = config.Default()
	s.cfg.Q3 = &config.Q3Config{}
	s.cfg.LLM.Providers = []gateway.ProviderConfig{{
		ID: "studio", Prefix: "mac", Enabled: true, Type: "openai-compatible",
		BaseURL: server.URL + "/proxy/v1/", APIKey: "private",
		ModelMetadata: map[string]llm.ModelMetadata{
			"org/chat": {MaxOutputTokens: 1024, Capabilities: &llm.ModelCapabilities{}},
		},
	}}
	s.providers = &providers{}
	defer s.providers.close()
	catalog := run(t, s, request{Action: "catalog"}).(modelCatalog)
	if catalog.ContextLengths["mac/org/chat"] != 65536 || catalog.ContextLengths["mac/review"] != 32768 || catalog.ContextLengths["mac/idle"] != 0 {
		t.Fatal(catalog.ContextLengths)
	}
	length.Store(49152)
	reads.Store(0)
	loop := &q3.Loop{Model: "mac/org/chat", ReviewModel: "mac/review"}
	if err := s.services(t.Context(), loop, false); err != nil || loop.ChatWindow != 49152 || loop.ReviewWindow != 32768 || reads.Load() != 1 {
		t.Fatal("expected one live lookup for both roles", err, loop.ChatWindow, loop.ReviewWindow, reads.Load())
	}
	v := s.settings()
	v.Providers[0].ContextLengths = map[string]int64{"org/chat": 24576, "custom": 4096}
	next, err := s.candidate(&v)
	if err != nil || s.cfg.LLM.Providers[0].ModelMetadata["org/chat"].ContextLength != 0 {
		t.Fatal("draft mutated the active configuration", err)
	}
	s.cfg = next
	g, err := gateway.NewContext(t.Context(), next.LLMGatewayConfig())
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	m, err := g.Model(t.Context(), "mac/org/chat")
	if err != nil || m.ContextLength != 24576 || m.DiscoveredContextLength != 49152 || m.MaxOutputTokens != 1024 {
		t.Fatal("override lost metadata", m, err)
	}
	reads.Store(0)
	budgets := g.ContextLengths(t.Context(), "mac/org/chat", "mac/custom")
	if budgets["mac/org/chat"] != 24576 || budgets["mac/custom"] != 4096 || reads.Load() != 0 {
		t.Fatal("manual budget not respected", budgets)
	}
	v = s.settings()
	v.Providers[0].ContextLengths = map[string]int64{}
	reset, err := s.candidate(&v)
	if err != nil {
		t.Fatal(err)
	}
	meta := reset.LLM.Providers[0].ModelMetadata
	if len(meta) != 1 || meta["org/chat"].MaxOutputTokens != 1024 || meta["org/chat"].Capabilities == nil || meta["org/chat"].ContextLength != 0 {
		t.Fatal("reset must preserve other metadata", meta)
	}
}

func TestProviderCatalog(t *testing.T) {
	var version atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"data":[{"id":"org/embedding-%d"},{"id":"skip"}]}`, version.Load())
	}))
	defer srv.Close()
	s := fixture(t, nil)
	url := srv.URL + "/v1"
	s.providers = &providers{}
	defer s.providers.close()
	s.cfg.LLM.Providers = []gateway.ProviderConfig{
		{ID: "studio", Prefix: "mac", Type: "openai-compatible", Enabled: true, BaseURL: url, ModelFilterRegex: "^org/"},
		{ID: "fixed", Type: "openai-compatible", Enabled: true, BaseURL: url, Models: []string{"only"}},
		{ID: "inactive", Type: "openai-compatible", BaseURL: url},
	}
	s.cfg.Decisions = decisions.Config{
		Providers: []decisions.ProviderConfig{{ID: "judge", Protocol: "openai", BaseURL: url}},
		Models:    []decisions.ModelConfig{{ID: "alias", ProviderID: "judge", Model: "org/judge"}},
	}
	got := run(t, s, request{Action: "catalog"}).(modelCatalog)
	if len(got.Models) != 2 || !slices.Contains(got.Models, modelChoice{"studio", "mac/org/embedding-0", "org/embedding-0"}) || !slices.Contains(got.Models, modelChoice{"fixed", "fixed/only", "only"}) {
		t.Fatalf("model routes: %+v", got)
	}
	if !slices.Contains(got.Judges, modelChoice{"judge", "alias", "org/judge"}) {
		t.Fatalf("alias: %+v", got.Judges)
	}
	version.Store(1)
	refreshed := run(t, s, request{Action: "catalog", Refresh: true}).(modelCatalog)
	if !slices.Contains(refreshed.Models, modelChoice{"studio", "mac/org/embedding-1", "org/embedding-1"}) || !slices.Contains(refreshed.Judges, modelChoice{"judge", "judge/org/embedding-1", "org/embedding-1"}) {
		t.Fatalf("stale: %+v", refreshed)
	}
	s.cfg.Embeddings = config.EmbeddingsConfig{BaseURL: url}
	direct := run(t, s, request{Action: "embeddingModels"}).([]string)
	if !slices.Contains(direct, "org/embedding-1") {
		t.Fatal(direct)
	}
}
