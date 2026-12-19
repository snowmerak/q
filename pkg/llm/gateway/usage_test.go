package gateway

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	llmprovider "github.com/snowmerak/q/v2/pkg/llm"
)

func TestUsageStreamOnWire(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			io.WriteString(w, `{"data":[{"id":"demo"}]}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		switch r.URL.Path {
		case "/chat/completions":
			io.WriteString(w, `data: {"id":"c","model":"demo","choices":[{"delta":{"content":"OK"}}],"usage":{"prompt_tokens":10,"completion_tokens":1,"prompt_tokens_details":{"cached_tokens":4,"cache_write_tokens":2}}}

data: {"id":"c","model":"demo","choices":[{"delta":{},"finish_reason":"stop"}],"usage":{"completion_tokens":4,"completion_tokens_details":{"reasoning_tokens":3}}}

data: {"vendor":"keep","usage":{"total_tokens":14,"estimated_cost":0.001}}

data: [DONE]

`)
		case "/responses":
			io.WriteString(w, `event: response.created
data: {"type":"response.created","response":{"model":"demo","usage":{"input_tokens":10,"input_tokens_details":{"cached_tokens":4,"cache_write_tokens":2}}}}

event: response.completed
data: {"type":"response.completed","response":{"model":"demo","vendor":"keep","usage":{"output_tokens":4,"output_tokens_details":{"reasoning_tokens":3},"estimated_cost":0.001}}}

`)
		}
	}))
	defer upstream.Close()
	g, err := New(Config{Providers: []ProviderConfig{{ID: "p", Type: "openai-compatible", Enabled: true, BaseURL: upstream.URL}}})
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	send := func(path, body string) string {
		t.Helper()
		rec := httptest.NewRecorder()
		g.InferenceHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/"+path, strings.NewReader(body)))
		if rec.Code != 200 {
			t.Fatalf("HTTP %d: %s", rec.Code, rec.Body)
		}
		return rec.Body.String()
	}
	const chat = `{"model":"p/demo","stream":true,"messages":[{"role":"user","content":"hey"}]`
	streamed := send("chat/completions", chat+"}")
	if !strings.Contains(streamed, `"content":"OK"`) || strings.Index(streamed, `"usage"`) < strings.Index(streamed, `"finish_reason"`) || !strings.HasSuffix(streamed, "data: [DONE]\n\n") || !strings.Contains(streamed, `"choices":[]`) {
		t.Fatalf("unexpected chat frames: %s", streamed)
	}
	responses := send("responses", `{"model":"p/demo","input":"hey","stream":true}`)
	if strings.Index(responses, `"usage"`) < strings.Index(responses, "event: response.completed") {
		t.Fatalf("early usage: %s", responses)
	}
	for _, wire := range []string{streamed, responses} {
		if strings.Count(wire, `"usage"`) != 1 {
			t.Fatalf("duplicate or missing usage: %s", wire)
		}
		for _, field := range []string{`"vendor":"keep"`, `"total_tokens":14`, `"reasoning_tokens":3`, `"cost":0.001`, `"cost_is_estimated":true`, `"cached_tokens":4`, `"cache_write_tokens":2`} {
			if !strings.Contains(wire, field) {
				t.Errorf("missing %s: %s", field, wire)
			}
		}
	}
	off := send("chat/completions", chat+`,"stream_options":{"include_usage":false}}`)
	if strings.Contains(off, `"usage"`) || !strings.Contains(off, `"content":"OK"`) {
		t.Fatalf("opt out: %s", off)
	}
}

type usageProvider struct{ phaseStreamProvider }

func (*usageProvider) ChatStream(context.Context, llmprovider.ChatRequest) (llmprovider.Stream, error) {
	return &phaseChunkStream{chunks: []*llmprovider.ChatChunk{
		{Usage: &llmprovider.Usage{PromptTokens: 10, PromptDetails: &llmprovider.TokenDetails{CachedTokens: 4, CacheWriteTokens: 2}}},
		{Usage: &llmprovider.Usage{CompletionTokens: 4, CompletionDetails: &llmprovider.CompletionTokenDetails{ReasoningTokens: 3}, Cost: new(0.005)}},
	}}, nil
}

func TestAdaptedResponseUsage(t *testing.T) {
	p := &usageProvider{}
	g := &Gateway{routes: map[string]*route{"mock": {provider: p}}}
	req := httptest.NewRequest("POST", "/v1/responses", strings.NewReader(`{"model":"mock/demo","input":"hey","stream":true}`))
	rec := httptest.NewRecorder()
	g.InferenceHandler().ServeHTTP(rec, req)
	var streamUsage map[string]any
	for _, line := range strings.Split(rec.Body.String(), "\n") {
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		var event struct {
			Response struct {
				Usage map[string]any `json:"usage"`
			} `json:"response"`
		}
		if err := json.Unmarshal([]byte(line[6:]), &event); err != nil {
			t.Fatal(err)
		}
		if event.Response.Usage != nil {
			streamUsage = event.Response.Usage
		}
	}
	u := llmprovider.UsageCounts{Input: new(10), Output: new(4), Reasoning: new(3), CacheRead: new(4), CacheWrite: new(2)}.Normalize()
	u.Cost = new(0.005)
	plain := buildResponseObject("mock/demo", responseRequest{}, &llmprovider.ChatResponse{Usage: u})
	if string(mustJSON(plain["usage"])) != string(mustJSON(streamUsage)) || streamUsage["total_tokens"] != float64(14) {
		t.Fatalf("plain=%s streamed=%s", mustJSON(plain), rec.Body)
	}
}
