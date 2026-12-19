package llmprovider

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestUsagePresence(t *testing.T) {
	for _, tc := range []struct{ data, want string }{
		{"null", "null"},
		{"{}", "null"},
		{`{"prompt_tokens":0,"completion_tokens":0}`, `{"completion_tokens":0,"prompt_tokens":0,"total_tokens":0}`},
		{`{"total_tokens":0}`, `{"total_tokens":0}`},
		{`{"prompt_tokens":3,"prompt_tokens_details":{"cached_tokens":0,"cache_write_tokens":null}}`, `{"prompt_tokens":3,"prompt_tokens_details":{"cached_tokens":0}}`},
	} {
		var u Usage
		if err := json.Unmarshal([]byte(tc.data), &u); err != nil {
			t.Fatal(err)
		}
		b, err := json.Marshal(u)
		if err != nil || string(b) != tc.want || u.Available() != (tc.want != "null") {
			t.Errorf("usage %s became %s: %v", tc.data, b, err)
		}
	}
	for _, response := range []any{ChatResponse{}, EmbeddingResponse{}} {
		b, err := json.Marshal(response)
		if err != nil || !strings.Contains(string(b), `"usage":null`) {
			t.Errorf("missing usage: %s %v", b, err)
		}
	}
}

func TestUsageSnapshotMerge(t *testing.T) {
	var u Usage
	for _, raw := range []string{
		`{"input_tokens":20,"output_tokens":1,"input_tokens_details":{"cached_tokens":4,"audio_tokens":7},"cost_details":{"upstream":0.02}}`,
		`{"completion_tokens":10,"prompt_tokens_details":{"cache_write_tokens":3},"completion_tokens_details":{"reasoning_tokens":6},"estimated_cost":0.03}`,
		`{"total_tokens":30}`,
	} {
		var snap Usage
		if err := json.Unmarshal([]byte(raw), &snap); err != nil {
			t.Fatal(err)
		}
		u.Merge(snap)
	}
	if u.TotalTokens != 30 || u.PromptTokens != 20 || u.CompletionTokens != 10 || u.Cost == nil || *u.Cost != 0.03 || !u.CostEstimated {
		t.Fatalf("merged: %+v", u)
	}
	for _, v := range []any{u, u.ResponseFields()} {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		for _, field := range []string{`"cached_tokens":4`, `"audio_tokens":7`, `"cache_write_tokens":3`, `"reasoning_tokens":6`, `"cost_details":{"upstream":0.02}`, `"cost_is_estimated":true`, `"cost":0.03`} {
			if !strings.Contains(string(b), field) {
				t.Errorf("missing %s in %s", field, b)
			}
		}
	}
	var zero Usage
	if err := json.Unmarshal([]byte(`{"cost":0,"estimated_cost":1,"completion_tokens":0}`), &zero); err != nil {
		t.Fatal(err)
	}
	u.Merge(zero)
	if u.Cost == nil || *u.Cost != 0 || u.CostEstimated || u.TotalTokens != 20 {
		t.Fatalf("explicit zero lost: %+v", u)
	}
}

func TestAgentUsageDetails(t *testing.T) {
	for _, raw := range []string{
		`{"inputTokens":2206,"outputTokens":31,"totalTokens":22347,"cachedReadTokens":20110}`,
		`{"inputTokens":22316,"outputTokens":31,"totalTokens":22347,"cachedInputTokens":20110}`,
		`{"inputTokens":2206,"outputTokens":31,"totalTokens":22347,"cachedReadTokens":20100,"cachedWriteTokens":10}`,
	} {
		if u := AgentUsage([]byte(raw)); u.PromptTokens != 22316 || u.TotalTokens != u.PromptTokens+u.CompletionTokens {
			t.Fatalf("cache normalization: %+v", u)
		}
	}
	for _, s := range []string{
		`{"inputTokens":10,"outputTokens":5,"reasoningOutputTokens":3,"cachedInputTokens":4,"cacheWriteInputTokens":2}`,
		`{"input_tokens":10,"output_tokens":5,"thought_tokens":3,"cached_read_tokens":4,"cached_write_tokens":2}`,
	} {
		u := AgentUsage([]byte(s))
		if u.TotalTokens != 15 || u.CompletionDetails == nil || u.CompletionDetails.ReasoningTokens != 3 || u.PromptDetails == nil || u.PromptDetails.CachedTokens != 4 || u.PromptDetails.CacheWriteTokens != 2 {
			t.Fatalf("agent usage %+v", u)
		}
	}
	if AgentUsage([]byte(`{"used":30,"size":1024}`)).Available() {
		t.Fatal("context window is not usage")
	}
}
