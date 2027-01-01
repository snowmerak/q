package q3

import (
	"context"
	"errors"
	"strings"
	"testing"

	llm "github.com/snowmerak/q/v3/pkg/llm"
)

func priorChat(t *testing.T, l *Loop) llm.ChatRequest {
	t.Helper()
	r, err := l.request(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	s := l.Session
	s.Window = Window{Model: l.Model, Used: estimate(r.Messages) + estimate(r.Tools) + 64, Limit: l.chatWindow()}
	s.Prompt.ToolDigest = toolDigest(r.Tools)
	return r
}

func TestCheckpointActiveToolPrefix(t *testing.T) {
	l := testLoop(t)
	l.Model, l.ChatWindow = "mock/chat", 32768
	c := &promptClient{script: script{{Content: "memo"}}}
	l.Client = c
	s := l.Session
	other, err := l.Agent.Session("", "")
	if err != nil {
		t.Fatal(err)
	}
	l.Agent.Docs["r"] = Document{ID: "r", Scope: "general", Kind: "archive", Source: other.ID + "/1/user", Text: "prior excerpt"}
	l.Agent.Docs["sk"] = Document{ID: "sk", Scope: "general", Kind: "skill", Source: "sk/SKILL.md", Text: "skill"}
	s.RecallIDs = []string{"r"}
	s.Hints = []HintBatch{{At: 0, IDs: []string{"sk"}}}
	s.Pending, s.Objective = true, "inspect the project"
	s.Clarifications = []string{"only txt files"}
	s.History = []llm.Message{{Role: llm.RoleUser, Content: "my original request"}}
	const ref = "loom://0123456789abcdef0123456789abcdef"
	add := func(name, result string) {
		m := calls(name, "{}")
		m.Role = llm.RoleAssistant
		s.History = append(s.History, m, llm.Message{Role: llm.RoleTool, ToolCallID: "c", Content: result})
	}
	add("list_directory", ref)
	add("wait", `{"command_id":"job","exit_code":3,"done":true,"output":"private log"}`)
	add("edit_file", "Edited file.txt lines 3..4 (1 replacement lines).")
	prev := priorChat(t, l)
	for s.Window.Used < l.ChatWindow*83/100 && len(c.requests) == 0 {
		// Vary the last chunk with the tool schema and any injected nudges.
		remaining := l.ChatWindow*83/100 - s.Window.Used
		add("read_file", strings.Repeat("a", min(2600, 4*remaining)))
		prev = priorChat(t, l)
	}
	if len(c.requests) != 0 {
		t.Fatal("fixture already compressed")
	}
	add("read_file", "newest"+strings.Repeat("b", 3050))
	before := string(promptJSON(s.History))
	next, err := l.request(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(c.requests) != 1 || len(s.Compactions) != 1 || s.Compactions[0].Mode != "prefix" || s.Compactions[0].CacheRead != nil {
		t.Fatalf("summary calls %d, metrics %+v", len(c.requests), s.Compactions)
	}
	checkPrefix(t, prev, c.requests[0])
	if !strings.Contains(prev.Messages[1].Content, "q_skill_hints") || !strings.Contains(prev.Messages[1].Content, "prior excerpt") {
		t.Fatal("fixture missing prompt metadata")
	}
	if s.Digest.Anchor != 1 || s.Digest.Covered != len(s.History) || !completeGroups(next.Messages) || !strings.HasPrefix(next.Messages[1].Content, "my original request") || !strings.HasPrefix(next.Messages[len(next.Messages)-1].Content, "newest") {
		t.Fatalf("broken active turn %+v", s.Digest)
	}
	for _, marker := range []string{"only txt files", s.Objective, ref, "memo", "job exit 3", "Edited file.txt"} {
		if !strings.Contains(next.Messages[0].Content, marker) {
			t.Fatal("missing", marker)
		}
	}
	if strings.Contains(next.Messages[0].Content, "private log") {
		t.Fatal("raw command output in checkpoint notes")
	}
	if len(next.Messages) >= len(prev.Messages)/2 || before != string(promptJSON(s.History)) {
		t.Fatal("bad replay size or changed transcript")
	}
	st, err := Load(l.Dir)
	if err != nil {
		t.Fatal(err)
	}
	l.State, l.Agent, l.Session = st, st.Agents[0], st.Agents[0].Sessions[0]
	checkPrefix(t, next, priorChat(t, l))
	if err := l.Agent.DeleteSession(other.ID); err != nil {
		t.Fatal(err)
	}
	if l.Session.Digest.Through != 0 || len(l.Session.MemoRecallIDs) != 0 {
		t.Fatal("memo still depends on deleted recall")
	}
}

func TestCheckpointOverlapAndDetachedDelta(t *testing.T) {
	l := testLoop(t)
	var windows []Window
	l.WindowProgress = func(w Window) { windows = append(windows, w) }
	l.Model, l.ChatWindow = "mock/chat", 32768
	c := &promptClient{script: script{{Content: "first memo"}, {Content: "second memo"}}}
	l.Client = c
	s := l.Session
	s.History = []llm.Message{{Role: llm.RoleUser, Content: "initial"}}
	priorChat(t, l)
	s.History = append(s.History,
		llm.Message{Role: llm.RoleAssistant, Content: strings.Repeat("a", 4*(l.ChatWindow*83/100-s.Window.Used))},
		llm.Message{Role: llm.RoleUser, Content: "covered sentinel"},
		llm.Message{Role: llm.RoleAssistant, Content: "covered reply"},
		llm.Message{Role: llm.RoleUser, Content: "delta only " + strings.Repeat("b", 5400)})
	r, err := l.request(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if s.Digest.Through != 2 || s.Digest.Covered != 4 || len(c.requests) != 1 || !strings.Contains(r.Messages[1].Content, "covered sentinel") {
		t.Fatalf("invalid overlap %+v", s.Digest)
	}
	if len(windows) != 2 || windows[0].Used != s.Compactions[0].Before || windows[1] != s.Window || windows[1].Used >= windows[0].Used {
		t.Fatalf("automatic compaction progress: %+v", windows)
	}
	if err := l.Compact(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(windows) != 4 || windows[3] != s.Window || windows[3].Used >= windows[2].Used {
		t.Fatalf("manual compaction progress: %+v", windows)
	}
	if len(c.requests) != 1 || s.Digest.Through != 4 || s.Compactions[1].Mode != "checkpoint" || s.Compactions[1].Calls != 0 {
		t.Fatal("duplicate summarization")
	}
	s.History = append(s.History, llm.Message{Role: llm.RoleAssistant, Content: "response"}, llm.Message{Role: llm.RoleUser, Content: "keep new user"})
	l.Model = "other/model"
	if err := l.Compact(t.Context()); err != nil {
		t.Fatal(err)
	}
	delta := c.requests[1].Messages[1].Content
	if !strings.Contains(delta, "first memo") || !strings.Contains(delta, "delta only") || strings.Contains(delta, "covered sentinel") || strings.Contains(delta, "keep new user") {
		t.Fatal("wrong detached range")
	}
}

func TestCheckpointBatchAndCancellation(t *testing.T) {
	l := testLoop(t)
	m := calls("read_file", "{}")
	m.Role = llm.RoleAssistant
	m.ToolCalls = append(m.ToolCalls, m.ToolCalls[0])
	s := l.Session
	s.History = []llm.Message{{Role: llm.RoleUser, Content: "first"}, m, {Role: llm.RoleTool, ToolCallID: "c"}, {Role: llm.RoleUser, Content: "keep"}}
	if l.Compact(t.Context()) == nil {
		t.Fatal("accepted duplicate IDs")
	}
	s.History[1].ToolCalls[1].ID = "d"
	if l.Compact(t.Context()) == nil {
		t.Fatal("accepted missing result")
	}
	s.History[1].ToolCalls = m.ToolCalls[:1]
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := l.Compact(ctx); !errors.Is(err, context.Canceled) || s.Digest.Through != 0 || len(s.Compactions) != 0 {
		t.Fatal("cancelled summary applied", err)
	}
	if (Digest{Through: 2, Anchor: 1}).valid(s.History) || (Digest{Through: 3, Covered: 5}).valid(s.History) {
		t.Fatal("invalid boundary accepted")
	}
	if got := toolOutcome("wait", `{"command_id":"job","exit_code":3,"done":true,"output":"private log"}`); got != "wait: job exit 3" {
		t.Fatal(got)
	}
}

type measuredChat struct{ promptClient }

func (m *measuredChat) Chat(ctx context.Context, req llm.ChatRequest) (*llm.ChatResponse, error) {
	r, err := m.promptClient.Chat(ctx, req)
	if err == nil {
		n := len(m.requests)
		read := 50
		if n == 2 {
			read = 0
		}
		r.Usage = llm.UsageCounts{Input: new(n * 100), CacheRead: &read}.Normalize()
	}
	return r, err
}

func TestCheckpointUsageFirstReplay(t *testing.T) {
	l := testLoop(t)
	l.Model = "mock/model"
	c := &measuredChat{}
	c.script = script{{Content: "summary"}, {Content: "first"}, {Content: "next"}}
	l.Client = c
	s := l.Session
	s.History = []llm.Message{{Role: llm.RoleUser, Content: "first"}, {Role: llm.RoleAssistant, Content: "done"}, {Role: llm.RoleUser, Content: "second"}}
	if err := l.Compact(t.Context()); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := l.complete(t.Context(), priorChat(t, l)); err != nil {
			t.Fatal(err)
		}
	}
	x := s.Compactions[0]
	if x.Mode != "detached" || x.Input != 100 || x.CacheRead == nil || *x.CacheRead != 50 || x.Replay == nil || x.Replay.Input != 200 || x.Replay.CacheRead == nil || *x.Replay.CacheRead != 0 {
		t.Fatalf("bad usage %+v", x)
	}
}
