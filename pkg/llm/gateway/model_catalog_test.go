package gateway

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	llmprovider "github.com/snowmerak/q/v2/pkg/llm"
	"github.com/snowmerak/q/v2/pkg/llm/decisions"
)

func TestSharedModelCatalog(t *testing.T) {
	reg, err := decisions.NewRegistry(decisions.Config{
		Providers: []decisions.ProviderConfig{{ID: "judge", Protocol: "openai", BaseURL: "https://example.invalid/v1"}},
		Models: []decisions.ModelConfig{
			{ID: "local/shared", ProviderID: "judge", Model: "upstream"},
			{ID: "alias", ProviderID: "judge", Model: "other", ContextWindow: 2048},
		},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	local := &route{prefix: "local", cachedModels: []llmprovider.Model{
		{ID: "local/shared", Object: "model", OwnedBy: "chat", ContextLength: 8192, Capabilities: &llmprovider.ModelCapabilities{ToolCalling: new(true)}},
	}}
	gw := &Gateway{routes: map[string]*route{"local": local}, order: []*route{local}}
	for _, g := range []*Gateway{gw, nil} {
		handler := g.InferenceHandlerWithDecisions(reg)
		get := func(path string, out any) {
			t.Helper()
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
			if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), out) != nil {
				t.Fatalf("%s: %s", path, rec.Body)
			}
		}
		var list struct{ Data []llmprovider.Model }
		get("/v1/models", &list)
		if len(list.Data) != 2 || list.Data[0].ID != "local/shared" || list.Data[1].ID != "alias" {
			t.Fatalf("catalog %+v", list)
		}
		for _, model := range list.Data {
			var detail llmprovider.Model
			get("/v1/models/"+model.ID, &detail)
			if !reflect.DeepEqual(detail, model) || detail.Object != "model" || detail.Capabilities == nil || !detail.Capabilities.Decisions {
				t.Fatalf("list %+v, detail %+v", model, detail)
			}
		}
		if m := list.Data[1]; m.OwnedBy != "judge" || m.ContextLength != 2048 {
			t.Fatalf("alias %+v", m)
		}
		if m := list.Data[0]; g != nil && (m.OwnedBy != "chat" || m.ContextLength != 8192 || m.Capabilities.ToolCalling == nil || !*m.Capabilities.ToolCalling) {
			t.Fatalf("lost chat metadata %+v", m)
		}
	}
	chat, err := gw.Models(t.Context())
	if err != nil || len(chat) != 1 || chat[0].Capabilities.Decisions {
		t.Fatalf("changed internal chat catalog %+v, err=%v", chat, err)
	}
}
