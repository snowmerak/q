package q3ui

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/snowmerak/q/v3/pkg/app/config"
	"github.com/snowmerak/q/v3/pkg/llm/decisions"
	"github.com/snowmerak/q/v3/pkg/llm/gateway"
)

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
