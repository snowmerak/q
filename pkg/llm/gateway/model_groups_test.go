package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	llmprovider "github.com/snowmerak/q/v3/pkg/llm"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestGroupCacheAffinityPerCandidate(t *testing.T) {
	scope := CacheConversationID("agent", "session", "group:chat")
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/v1/models" {
			_, _ = io.WriteString(w, `{"data":[{"id":"one"},{"id":"two"}]}`)
			return
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		model, _ := body["model"].(string)
		if body["conversation_id"] != nil || body["prompt_cache_key"] != CacheConversationID(scope, "p/"+model) {
			t.Errorf("wrong cache key or leaked thread for %s", model)
		}
		if model == "one" {
			w.WriteHeader(503)
			return
		}
		_, _ = io.WriteString(w, `{"model":"two","choices":[{"message":{"role":"assistant","content":"ok"}}]}`)
	}))
	defer upstream.Close()
	g, err := New(Config{Providers: []ProviderConfig{{ID: "provider", Type: "openai-compatible", Prefix: "p", Enabled: true, BaseURL: upstream.URL + "/v1"}},
		ModelGroups: map[string]ModelGroupConfig{"chat": {Candidates: []ModelCandidateConfig{{Model: "p/one"}, {Model: "p/two"}}}}})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := g.Close(); err != nil {
			t.Error(err)
		}
	}()
	for range 2 {
		resp, err := g.Chat(t.Context(), llmprovider.ChatRequest{Model: "group:chat", ConversationID: scope, Messages: []llmprovider.Message{{Role: llmprovider.RoleUser, Content: "hello"}}})
		if err != nil || resp.ConversationID != scope {
			t.Fatalf("lost group key: %v, %v", resp, err)
		}
	}
}

func TestGroupModelMetadata(t *testing.T) {
	for _, path := range []string{"/v1/chat/completions", "/v1/responses"} {
		for _, stream := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/stream=%t", path, stream), func(t *testing.T) {
				var primary, backup atomic.Int32
				upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", "application/json")
					if r.URL.Path == "/v1/models" {
						io.WriteString(w, `{"data":[{"id":"one"},{"id":"two"}]}`)
						return
					}
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Error(err)
						return
					}
					if body["model"] == "one" {
						primary.Add(1)
						w.WriteHeader(503)
						io.WriteString(w, `{"error":{"message":"unavailable"}}`)
						return
					}
					backup.Add(1)
					if body["model"] != "two" || body["conversation_id"] != nil || body["previous_response_id"] != nil || r.Header.Get("X-Session-Id") != "" {
						t.Error("wrong fallback request", body)
					}
					if stream {
						w.Header().Set("Content-Type", "text/event-stream")
					}
					if path == "/v1/responses" {
						if effort, ok := body["reasoning"].(map[string]any); !ok || effort["effort"] != "high" {
							t.Error("missing effort", body)
						}
						data := `{"id":"resp","model":"snapshot","metadata":{"keep":"yes"},"output":[],"usage":{"input_tokens":4,"output_tokens":2,"total_tokens":6}}`
						if stream {
							fmt.Fprintf(w, "event: response.completed\ndata: {\"type\":\"response.completed\",\"response\":%s}\n\n", data)
						} else {
							io.WriteString(w, data)
						}
					} else {
						if body["reasoning_effort"] != "high" {
							t.Error("missing effort", body)
						}
						if stream {
							io.WriteString(w, `data: {"id":"answer","model":"snapshot","choices":[{"index":0,"delta":{"content":"ok"}}],"metadata":{"keep":"yes"}}

data: {"choices":[],"usage":{"prompt_tokens":4,"completion_tokens":2,"total_tokens":6}}

data: [DONE]

`)
						} else {
							io.WriteString(w, `{"id":"answer","model":"snapshot","metadata":{"keep":"yes"},"choices":[{"message":{"role":"assistant","content":"ok"}}],"usage":{"prompt_tokens":4,"completion_tokens":2,"total_tokens":6}}`)
						}
					}
				}))
				defer upstream.Close()
				cfg := Config{Providers: []ProviderConfig{
					{ID: "p1", Type: "openai-compatible", Prefix: "a", Enabled: true, BaseURL: upstream.URL + "/v1"},
					{ID: "p2", Type: "openai-compatible", Prefix: "b", Enabled: true, BaseURL: upstream.URL + "/v1"},
				}, ModelGroups: map[string]ModelGroupConfig{"heavy": {Candidates: []ModelCandidateConfig{{Model: "a/one", Timeout: "5s"}, {Model: "b/two", ReasoningEffort: "high"}}}}}
				gw, err := New(cfg)
				if err != nil {
					t.Fatal(err)
				}
				defer gw.Close()
				if info, err := gw.Model(t.Context(), "group:heavy"); err != nil || info.OwnedBy != "model_group" {
					t.Fatal(info, err)
				}
				models, err := gw.Models(t.Context())
				if err != nil || models[len(models)-1].ID != "group:heavy" {
					t.Fatal(models, err)
				}
				body := fmt.Sprintf(`{"model":"group:heavy","input":"hi","messages":[{"role":"user","content":"hi"}],"stream":%t,"conversation_id":"old"}`, stream)
				req := httptest.NewRequest("POST", path, strings.NewReader(body))
				req.Header.Set("X-Session-Id", "old-session")
				rec := httptest.NewRecorder()
				gw.Handler().ServeHTTP(rec, req)
				raw := rec.Body.String()
				if rec.Code != 200 || primary.Load() != 1 || backup.Load() != 1 || strings.Contains(raw, "unavailable") || !strings.Contains(raw, `"keep":"yes"`) || !strings.Contains(raw, `"total_tokens":6`) {
					t.Fatalf("got %d %s (%d,%d)", rec.Code, raw, primary.Load(), backup.Load())
				}
				checked := 0
				for _, line := range strings.Split(raw, "\n") {
					line = strings.TrimPrefix(line, "data: ")
					if !strings.HasPrefix(line, "{") {
						continue
					}
					var event map[string]json.RawMessage
					if err := json.Unmarshal([]byte(line), &event); err != nil {
						t.Fatal(err)
					}
					if nested := event["response"]; nested != nil {
						line = string(nested)
					}
					var obj struct {
						Model string
						Route llmprovider.ModelRoute `json:"model_metadata"`
					}
					if err := json.Unmarshal([]byte(line), &obj); err != nil {
						t.Fatal(err)
					}
					expected := llmprovider.ModelRoute{RequestedModel: "group:heavy", ActualModel: "b/two", ProviderID: "p2", UpstreamModel: "snapshot", Fallback: true}
					if obj.Model != "group:heavy" || obj.Route != expected {
						t.Fatal("wrong metadata", line)
					}
					checked++
				}
				if checked == 0 {
					t.Fatal(raw)
				}
			})
		}
	}
}

type groupTestProvider struct {
	phaseStreamProvider
	calls atomic.Int32
}

func (p *groupTestProvider) Chat(ctx context.Context, r llmprovider.ChatRequest) (*llmprovider.ChatResponse, error) {
	p.calls.Add(1)
	if r.Model == "slow" {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return &llmprovider.ChatResponse{Model: "reported", Choices: []llmprovider.Choice{}}, nil
}
func (p *groupTestProvider) ChatStream(ctx context.Context, r llmprovider.ChatRequest) (llmprovider.Stream, error) {
	p.calls.Add(1)
	return &groupTestStream{failFirst: r.Model == "slow"}, nil
}

type groupTestStream struct{ failFirst bool }

func (s *groupTestStream) Recv() (*llmprovider.ChatChunk, error) {
	if s.failFirst {
		return nil, context.DeadlineExceeded
	}
	s.failFirst = true
	return &llmprovider.ChatChunk{Model: "snapshot", Choices: []llmprovider.Choice{{Delta: &llmprovider.Message{Content: "ok"}}}}, nil
}
func (*groupTestStream) Close() error { return nil }

func TestGroupAttemptBoundaries(t *testing.T) {
	p := &groupTestProvider{}
	gw := &Gateway{routes: map[string]*route{"a": {id: "provider", prefix: "a", provider: p}}, groups: map[string][]modelCandidate{"group:test": {
		{ModelCandidateConfig: ModelCandidateConfig{Model: "a/slow"}, timeout: time.Millisecond},
		{ModelCandidateConfig: ModelCandidateConfig{Model: "a/fast"}},
		{ModelCandidateConfig: ModelCandidateConfig{Model: "a/never"}},
	}}}
	request := llmprovider.ChatRequest{Model: "group:test"}
	response, err := gw.Chat(t.Context(), request)
	if err != nil || response.ModelMetadata.ActualModel != "a/fast" || response.ModelMetadata.UpstreamModel != "reported" {
		t.Fatal(response, err)
	}
	p.calls.Store(0)
	result, _, err := gw.startChat(t.Context(), request, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer result.stream.Close()
	first, err := result.stream.Recv()
	if err != nil || first.ModelMetadata.ActualModel != "a/fast" {
		t.Fatal(first, err)
	}
	if _, err := result.stream.Recv(); !errors.Is(err, context.DeadlineExceeded) || p.calls.Load() != 2 {
		t.Fatal("replayed after commit", err)
	}
	rec := httptest.NewRecorder()
	gw.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/responses", strings.NewReader(`{"model":"group:test","input":"hi"}`)))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"actual_model":"a/fast"`) {
		t.Fatal(rec.Body.String())
	}
	var calls int
	_, err = gw.dispatch(t.Context(), "group:test", func(a *modelAttempt) error { calls++; return errors.New("invalid tool") })
	if err == nil || calls != 1 {
		t.Fatal("retried a permanent error")
	}
	ctx, cancel := context.WithCancel(t.Context())
	_, err = gw.dispatch(ctx, "group:test", func(a *modelAttempt) error { calls++; cancel(); return context.DeadlineExceeded })
	if !errors.Is(err, context.Canceled) || calls != 2 {
		t.Fatal("retried cancellation", err)
	}
}

func TestGroupConfigAndCircuit(t *testing.T) {
	cfg := Config{Providers: []ProviderConfig{{ID: "p", Models: []string{"valid"}}}}
	for _, c := range []ModelCandidateConfig{{Model: "p/valid", Timeout: "-1s"}, {Model: "p/other"}, {Model: "group:cycle"}, {Model: "missing/id"}} {
		cfg.ModelGroups = map[string]ModelGroupConfig{"test": {Candidates: []ModelCandidateConfig{c}}}
		if ValidateModelGroups(cfg) == nil {
			t.Fatal(c)
		}
	}
	var circuit modelCircuit
	for range 3 {
		circuit.finish(false, true)
	}
	if circuit.allow(time.Now()) {
		t.Fatal("circuit not open")
	}
	later := time.Now().Add(time.Minute)
	if !circuit.allow(later) || circuit.allow(later) {
		t.Fatal("only one probe expected")
	}
	circuit.finish(true, false)
	if !circuit.allow(time.Now()) {
		t.Fatal("circuit did not recover")
	}
}
func TestNoFallbackOnInvalidRequestAndDirectMetadata(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/v1/models" {
			io.WriteString(w, `{"data":[{"id":"bad"},{"id":"ok"}]}`)
			return
		}
		calls.Add(1)
		var req struct{ Model string }
		json.NewDecoder(r.Body).Decode(&req)
		if req.Model == "bad" {
			w.WriteHeader(429)
			io.WriteString(w, `{"error":{"message":"limit"}}`)
			return
		}
		io.WriteString(w, `{"model":"snapshot","choices":[]}`)
	}))
	defer server.Close()
	gw, err := New(Config{Providers: []ProviderConfig{{ID: "p", Type: "openai-compatible", Enabled: true, BaseURL: server.URL + "/v1"}}, ModelGroups: map[string]ModelGroupConfig{"test": {Candidates: []ModelCandidateConfig{{Model: "p/bad"}, {Model: "p/ok"}}}}})
	if err != nil {
		t.Fatal(err)
	}
	defer gw.Close()
	post := func(id string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		gw.Handler().ServeHTTP(w, httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(fmt.Sprintf(`{"model":%q,"messages":[{"role":"user","content":"hi"}]}`, id))))
		return w
	}
	if rec := post("group:test"); rec.Code != 429 || calls.Load() != 1 {
		t.Fatalf("429 was retried or masked: %d %s", rec.Code, rec.Body.String())
	}
	if rec := post("p/ok"); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"actual_model":"p/ok"`) || !strings.Contains(rec.Body.String(), `"fallback":false`) {
		t.Fatal(rec.Body.String())
	}
}
