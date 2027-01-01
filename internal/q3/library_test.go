package q3

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/snowmerak/q/v3/pkg/app/config"
	"github.com/snowmerak/q/v3/pkg/llm/decisions"
)

func TestRank(t *testing.T) {
	used := make(chan string, 3)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == "GET" {
			_, _ = fmt.Fprint(w, `{"models":[{"name":"mock"}]}`)
			return
		}
		var req struct {
			Model     string
			Questions map[string]struct{ Type string }
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
		}
		used <- req.Model
		if len(req.Questions) != 2 || req.Questions["d1"].Type != "score" {
			t.Error("expected one batch of two score questions")
		}
		_, _ = fmt.Fprint(w, `{"model":"mock","usage":{"input_tokens":10,"output_tokens":0},"answers":{"d0":{"type":"score","confidence":1,"score":1,"probabilities":{"0":0,"1":1,"2":0,"3":0,"4":0}},"d1":{"type":"score","confidence":1,"score":4,"probabilities":{"0":0,"1":0,"2":0,"3":0,"4":1}}}}`)
	}))
	defer srv.Close()
	j, err := decisions.NewRegistry(decisions.Config{Providers: []decisions.ProviderConfig{{ID: "local", Protocol: "jev", BaseURL: srv.URL}}, DefaultModelID: "local/mock"}, os.Getenv)
	if err != nil {
		t.Fatal(err)
	}
	l := skillLoop(t)
	l.Library.judge = j
	a := l.Agent
	for id := range a.Docs {
		if id != "s0" && id != "s1" {
			delete(a.Docs, id)
		}
	}
	b := &Agent{ID: uuid.NewString(), Docs: a.Docs, Models: AgentModels{Decisions: "local/other"}}
	for _, agent := range []*Agent{a, b, a} {
		docs, err := l.Library.Find(t.Context(), agent, "general", "skill", "test", 2)
		if err != nil || len(docs) != 2 || docs[0].ID != "s1" {
			t.Fatal("rank order", docs, err)
		}
		want := "mock"
		if agent == b {
			want = "other"
		}
		select {
		case got := <-used:
			if got != want {
				t.Fatalf("used %q, want %q", got, want)
			}
		default:
			t.Fatal("skipped ranking")
		}
	}
}

func TestQdrantEmbeddingGateway(t *testing.T) {
	url := os.Getenv("Q3_TEST_QDRANT")
	if url == "" {
		t.Skip("set Q3_TEST_QDRANT")
	}
	t.Setenv("Q3_SEARCH_DRIVER", "qdrant")
	t.Setenv("Q3_SEARCH_URL", url)
	t.Setenv("Q3_SEARCH_INDEX", "test_"+uuid.NewString())
	t.Setenv("Q3_SEARCH_TOKEN", "")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/models") {
			_, _ = fmt.Fprint(w, `{"data":[{"id":"model"}]}`)
			return
		}
		var req struct{ Input any }
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
		}
		if !strings.Contains(fmt.Sprint(req.Input), "자전거를") {
			t.Error("embedding must receive original text")
		}
		_, _ = fmt.Fprint(w, `{"data":[{"index":0,"object":"embedding","embedding":[0,1]}],"model":"model","object":"list"}`)
	}))
	defer srv.Close()
	cfg := config.Default()
	cfg.Embeddings = config.EmbeddingsConfig{Enabled: true, BaseURL: srv.URL + "/v1", Dimensions: 2, Model: "model", TimeoutMS: 5000}
	ctx := t.Context()
	var warning bytes.Buffer
	lib, err := NewLibrary(ctx, t.TempDir(), cfg, &warning)
	if err != nil {
		t.Fatal(err)
	}
	defer lib.Close()
	defer func() {
		if _, err := lib.search.request(ctx, "DELETE", "/collections/"+lib.search.name, nil, nil); err != nil {
			t.Error(err)
		}
	}()
	a := Agent{ID: uuid.NewString(), Docs: map[string]Document{}}
	a.Add("knowledge", "general", "test", "자전거를 빌렸다")
	if err = lib.Sync(ctx, &a, false); err != nil {
		t.Fatal(err)
	}
	docs, err := lib.Find(ctx, &a, "general", "knowledge", "자전거를 찾는다", 0)
	if err != nil || len(docs) != 1 {
		t.Fatalf("hits %d, err %v", len(docs), err)
	}
}
