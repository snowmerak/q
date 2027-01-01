package q3

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	llm "github.com/snowmerak/q/v3/pkg/llm"
)

type promptClient struct {
	script
	requests []llm.ChatRequest
}

func (c *promptClient) Chat(ctx context.Context, r llm.ChatRequest) (*llm.ChatResponse, error) {
	c.requests = append(c.requests, r)
	return c.script.Chat(ctx, r)
}

func checkPrefix(t *testing.T, a, b llm.ChatRequest) {
	t.Helper()
	n := len(a.Messages)
	if a.ConversationID == "" || a.ConversationID != b.ConversationID || !reflect.DeepEqual(a.Tools, b.Tools) || len(b.Messages) < n || !reflect.DeepEqual(a.Messages, b.Messages[:n]) {
		t.Fatalf("prefix, tools or key changed at %d -> %d messages", n, len(b.Messages))
	}
}

func TestStablePromptAcrossTasksAndReload(t *testing.T) {
	l := skillLoop(t)
	l.Model = "provider/chat"
	l.Approve = func(string, string) (bool, error) { return true, nil }
	client := &promptClient{script: script{
		calls("task_start", `{"objective":"check"}`),
		calls("get_skill", `{"id":"s0"}`),
		{Content: "checked"},
		calls("task_complete", `{"outcome":"succeeded","summary":"verified","reply":""}`),
		{Content: "next"},
	}}
	l.Client = client
	if err := l.Turn(t.Context(), "go"); err != nil {
		t.Fatal(err)
	}
	st, err := Load(l.Dir)
	if err != nil {
		t.Fatal(err)
	}
	l.State, l.Agent, l.Session = st, st.Agents[0], st.Agents[0].Sessions[0]
	if err := st.SetName(l.Agent, "라온"); err != nil {
		t.Fatal(err)
	}
	if err := l.Turn(t.Context(), "hello"); err != nil {
		t.Fatal(err)
	}
	if len(client.requests) != 6 {
		t.Fatal(len(client.requests))
	}
	for i, r := range client.requests[1:] {
		checkPrefix(t, client.requests[i], r)
	}
	start := client.requests[1].Messages
	last := client.requests[4].Messages
	change := last[len(last)-1].Content
	if !strings.Contains(start[len(start)-1].Content, `"active_task":"check"`) || !strings.Contains(change, `"active_task":""`) || !strings.Contains(change, "라온") || !strings.Contains(last[1].Content, "s0") {
		t.Fatal("missing active task, profile change or skill hint")
	}
	data, _ := json.Marshal([]any{l.Session.History, l.Agent.Learning.Queue})
	for _, marker := range []string{"q_context", "q_skill_hints", "Q3 task reminder"} {
		if strings.Contains(string(data), marker) {
			t.Fatal("synthetic context became evidence", marker)
		}
	}
}

func TestPromptRecallAndNativeReplayIsolation(t *testing.T) {
	l := testLoop(t)
	l.Model = "route/a"
	other, err := l.Agent.Session("", "")
	if err != nil {
		t.Fatal(err)
	}
	l.Agent.Docs["r"] = Document{ID: "r", Scope: "general", Kind: "archive", Source: other.ID + "/1/user", Text: "private excerpt"}
	l.Session.RecallIDs = []string{"r"}
	l.record(llm.Message{Role: llm.RoleUser, Content: "first"})
	request := func() llm.ChatRequest {
		t.Helper()
		r, err := l.request(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	first := request()
	if !strings.Contains(first.Messages[1].Content, "private excerpt") {
		t.Fatal("missing recall")
	}
	l.record(llm.Message{Role: llm.RoleAssistant, Content: "ok", ResponseModel: "a", ResponseOutput: []json.RawMessage{json.RawMessage(`{"type":"message","id":"item"}`)}})
	l.Session.RecallIDs = nil
	l.record(llm.Message{Role: llm.RoleUser, Content: "next"})
	if err := l.State.Save(); err != nil {
		t.Fatal(err)
	}
	st, err := Load(l.Dir)
	if err != nil {
		t.Fatal(err)
	}
	l.State, l.Agent, l.Session = st, st.Agents[0], st.Agents[0].Sessions[0]
	second := request()
	checkPrefix(t, first, second)
	if len(second.Messages[2].ResponseOutput) != 1 || second.Messages[3].Content != "next" {
		t.Fatal("native replay missing or stale recall")
	}
	l.Model = "another/a"
	switched := request()
	if switched.ConversationID == first.ConversationID || len(switched.Messages[2].ResponseOutput) > 0 {
		t.Fatal("cross-route replay")
	}
	l.Model = "route/a"
	l.ACP = true
	if r := request(); r.ConversationID != "q3:"+l.Agent.ID+"/"+l.Session.ID || len(r.Tools) != 0 || len(r.Messages[2].ResponseOutput) != 0 {
		t.Fatal("changed ACP thread")
	}
	l.ACP = false
	if err = l.Agent.DeleteSession(other.ID); err != nil {
		t.Fatal(err)
	}
	if data, _ := json.Marshal(request().Messages); strings.Contains(string(data), "private excerpt") {
		t.Fatal("deleted recall replayed")
	}
}

func TestPrefixSummaryAndDetachedRetry(t *testing.T) {
	l := testLoop(t)
	l.Model = "mock/model"
	c := &promptClient{script: script{
		{Content: "first reply"}, {Content: "first reply"},
		{Content: "second reply"}, {Content: "second reply"},
		calls("read_file", "{}"), {Content: "memo"},
	}}
	l.Client = c
	for _, input := range []string{"first", "keep latest"} {
		if err := l.Turn(t.Context(), input); err != nil {
			t.Fatal(err)
		}
	}
	if err := l.Compact(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(c.requests) != 6 || l.Session.Digest.Text != "memo" {
		t.Fatalf("bad fallback %d %+v", len(c.requests), l.Session.Digest)
	}
	summary, retry := c.requests[4], c.requests[5]
	checkPrefix(t, c.requests[0], summary)
	if strings.Contains(string(promptJSON(summary.Messages)), "keep latest") || retry.ConversationID == summary.ConversationID || len(retry.Tools) != 0 {
		t.Fatal("wrong summary input or fallback affinity")
	}
}

func TestCacheReportingCoverage(t *testing.T) {
	l := testLoop(t)
	m := meter{l.Agent, l.Session}
	var u llm.Usage
	for _, raw := range []string{
		`{"prompt_tokens":100,"prompt_tokens_details":{"cached_tokens":80}}`,
		`{"prompt_tokens_details":{"cache_write_tokens":5}}`,
		`{"completion_tokens":20}`,
	} {
		var part llm.Usage
		if err := json.Unmarshal([]byte(raw), &part); err != nil {
			t.Fatal(err)
		}
		u.Merge(part)
	}
	for _, usage := range []llm.Usage{u, {PromptTokens: 500}, llm.UsageCounts{Input: new(60), CacheRead: new(0)}.Normalize(), llm.UsageCounts{CacheWrite: new(0)}.Normalize()} {
		m.add("chat", "model", time.Now(), usage, nil)
	}
	for _, r := range []Metric{l.Agent.Usage[0], l.Session.Usage[0]} {
		if r.CacheRead != 80 || r.CacheWrite != 5 || r.CacheInputTokens != 160 || r.CacheHitTokens != 80 || r.CacheReadsReported != 2 || r.CacheWritesReported != 2 || r.Input != 660 || r.Total != 680 {
			t.Fatalf("incorrect usage: %+v", r)
		}
	}
}
