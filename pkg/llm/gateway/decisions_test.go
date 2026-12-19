package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	sdk "github.com/snowmerak/decisions"
	"github.com/snowmerak/q/v2/pkg/llm/decisions"
)

func TestDecisionsProtocolBridge(t *testing.T) {
	var evaluations atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			io.WriteString(w, `{"models":[{"name":"jev-1"},{"name":"excluded"}]}`)
			return
		}
		evaluations.Add(1)
		if r.URL.Path != "/systemone" {
			t.Errorf("path %s", r.URL.Path)
		}
		var body struct {
			State  string
			Model  string
			Assets map[string]struct {
				Data string `json:"data_base64"`
			}
			Questions map[string]struct{ Type string }
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if body.Model != "jev-1" || body.State != "red apple" || body.Assets["photo"].Data != "YQ==" || body.Questions["is_red"].Type != "noul" {
			t.Errorf("bad Jev request %+v", body)
		}
		io.WriteString(w, `{"model":"jev-1","usage":{"input_tokens":10,"output_tokens":0,"estimated_cost":0.02},
  "answers":{"is_red":{"type":"noul","noul":0.97},"color":{"type":"choice","choice":"red","confidence":1,"probabilities":{"red":1,"blue":0}},
  "quality":{"type":"score","score":0.8,"confidence":0.95,"probabilities":{"0":0.2,"1":0.8}},"other":{"type":"refusal"}}}`)
	}))
	defer upstream.Close()
	g, err := New(Config{Decisions: decisions.Config{Providers: []decisions.ProviderConfig{{ID: "judge", Protocol: "jev", BaseURL: upstream.URL, ModelFilterRegex: "^jev-"}}}})
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	server := httptest.NewServer(g.InferenceHandler())
	defer server.Close()
	client, err := sdk.NewClient(sdk.Config{API: sdk.DecisionAPI, BaseURL: server.URL + "/v1", Model: "judge/jev-1", HTTPClient: server.Client()})
	if err != nil {
		t.Fatal(err)
	}
	listed, err := client.ListModels(t.Context())
	if err != nil || len(listed) != 1 || listed[0].ID != "judge/jev-1" || !strings.Contains(string(listed[0].Raw), `"decisions":true`) {
		t.Fatalf("SDK catalog = %+v, err = %v", listed, err)
	}
	resp, err := client.Evaluate(t.Context(), sdk.Request{
		Input: sdk.Input{State: "red apple", Assets: map[string]sdk.ImageAsset{"photo": {Format: "png", DataBase64: "YQ=="}}},
		Questions: sdk.Questions{
			"is_red":  sdk.NoulQuestion{Instructions: "Is it red?"},
			"color":   sdk.ChoicesQuestion{Instructions: "Color?", Choices: []sdk.Choice{{Value: "red"}, {Value: "blue"}}},
			"quality": sdk.ScoreQuestion{Instructions: "Quality?", Levels: []sdk.Level{{Label: "low"}, {Label: "high"}}},
			"other":   sdk.NoulQuestion{Instructions: "Unknown?"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Model != "judge/jev-1" || resp.Answers["is_red"].(sdk.NoulAnswer).Probability != 0.97 || resp.Answers["color"].(sdk.ChoiceAnswer).Choice != "red" || resp.Answers["quality"].(sdk.ScoreAnswer).Score != 0.8 || resp.Answers["other"] != (sdk.RefusalAnswer{}) ||
		resp.Usage.TotalTokens != 10 || !strings.Contains(string(resp.Usage.Raw), `"cost_is_estimated":true`) {
		t.Fatalf("unexpected answer %+v", resp)
	}
	const q = `{"type":"predicate","name":"a","instructions":"Red?"}`
	for _, body := range []string{
		`{"model":"judge/excluded","input":"red","questions":[` + q + `]}`,
		`{"model":"judge/jev-1","input":"red","questions":[` + q + `,` + q + `]}`,
		`{"model":"judge/jev-1","input":"red","stream":true,"questions":[` + q + `]}`,
		`{"model":"judge/jev-1","input":"red","questions":[{"type":"choice","name":"x","instructions":"color?"}]}`,
		`{"model":"judge/jev-1","input":[{"role":"user","content":[{"type":"input_image","image_url":"https://example.org/a"}]}],"questions":[` + q + `]}`,
		`{"model":"judge/jev-1","questions":[` + q + `]}`,
	} {
		rec := httptest.NewRecorder()
		g.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/decisions", strings.NewReader(body)))
		if rec.Code != 400 {
			t.Errorf("bad status %d for %s", rec.Code, body)
		}
	}
	if evaluations.Load() != 1 {
		t.Fatalf("unexpected downstream requests %d", evaluations.Load())
	}
}

func TestDecisionsGeminiDefault(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			io.WriteString(w, `{"models":[]}`)
			return
		}
		io.WriteString(w, `{"usage":{"total_input_tokens":12,"total_output_tokens":0},"answers":{"one":{"type":"noul","noul":0.1,"confidence":0.9},"two":{"type":"refusal"}}}`)
	}))
	defer upstream.Close()
	g, err := New(Config{Decisions: decisions.Config{
		Providers: []decisions.ProviderConfig{{ID: "gem", Protocol: "gemini", BaseURL: upstream.URL}},
		Models:    []decisions.ModelConfig{{ID: "default-judge", ProviderID: "gem", Model: "demo"}}, DefaultModelID: "default-judge",
	}})
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	rec := httptest.NewRecorder()
	g.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/decisions", strings.NewReader(`{"input":"OK","questions":[{"name":"two","type":"predicate","instructions":"A?"},{"name":"one","type":"predicate","instructions":"B?"}]}`)))
	var body struct {
		Model   string
		Usage   map[string]int
		Answers []struct {
			Name, Type string
			Confidence float64
		}
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || rec.Code != 200 || body.Model != "default-judge" || len(body.Answers) != 2 || body.Answers[0].Name != "two" || body.Answers[1].Confidence != 0.9 || body.Answers[1].Type != "predicate" || len(body.Usage) != 3 || body.Usage["total_tokens"] != 12 || body.Usage["input_tokens"] != 12 {
		t.Fatalf("unexpected result %s %v", rec.Body, err)
	}
}
