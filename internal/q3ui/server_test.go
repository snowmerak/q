package q3ui

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/snowmerak/q/v3/internal/q3"
	llm "github.com/snowmerak/q/v3/pkg/llm"
)

func TestStatisticsSharesOnlyCounters(t *testing.T) {
	s := fixture(t, replies{{Content: "private answer"}})
	a := run(t, s, request{Action: "create", Text: "writer"}).(data)["Agent"].(string)
	run(t, s, request{Action: "create", Text: "editor"})
	sent := run(t, s, request{Action: "send", Agent: a, Text: "private prompt"}).(status)
	until(t, s, func(st status) bool { return !st.Busy })
	result := run(t, s, request{Action: "statistics"}).(data)
	agents := result["Agents"].([]agentUsage)
	if len(agents) != 2 || agents[0].ID != a || agents[0].Usage[0].Calls != 2 || len(agents[0].Traffic.Daily) != 1 || len(agents[1].Usage) != 0 {
		t.Fatal(agents)
	}
	raw, err := json.Marshal(result)
	if err != nil || strings.Contains(string(raw), "private") || strings.Contains(string(raw), sent.Session) {
		t.Fatal("statistics exposed session details", err)
	}
}

func TestDeleteSession(t *testing.T) {
	s := fixture(t, replies{{Content: "reply"}})
	a := run(t, s, request{Action: "create", Text: "A"}).(data)["Agent"].(string)
	b := run(t, s, request{Action: "create", Text: "B"}).(data)["Agent"].(string)
	sent := run(t, s, request{Action: "send", Agent: a, Text: "first"}).(status)
	until(t, s, func(st status) bool { return !st.Busy })
	for _, r := range []request{
		{Action: "deleteSession", Agent: b, Session: sent.Session},
		{Action: "deleteSession", Agent: a},
		{Action: "deleteSession", Agent: "A", Session: sent.Session},
	} {
		if _, err := s.handle(t.Context(), r); err == nil {
			t.Fatal("accepted invalid deletion", r)
		}
	}
	s.client = nil
	s.cfg.LLM.Roles.ChatModel = ""
	run(t, s, request{Action: "deleteSession", Agent: a, Session: sent.Session})
	until(t, s, func(st status) bool { return !st.Busy })
	v := run(t, s, request{Action: "view", Agent: a, Session: sent.Session}).(view)
	if len(v.Sessions) != 0 || len(v.Messages) != 0 || v.CanLearn || len(v.Agents) != 2 {
		t.Fatal("not deleted", v)
	}
	if _, err := s.handle(t.Context(), request{Action: "deleteSession", Agent: a, Session: sent.Session}); err == nil {
		t.Fatal("deleted missing session")
	}
}

func TestEditAgentName(t *testing.T) {
	s := fixture(t, nil)
	a := run(t, s, request{Action: "create", Text: "개발"}).(data)["Agent"].(string)
	b := run(t, s, request{Action: "create", Text: "연구"}).(data)["Agent"].(string)
	if got := run(t, s, request{Action: "agentName", Agent: a, Text: " 루나 "}).(data)["Name"]; got != "루나" {
		t.Fatal(got)
	}
	for _, text := range []string{" ", "첫줄\n둘째줄", "a\x00b", strings.Repeat("x", 513)} {
		if _, err := s.handle(t.Context(), request{Action: "agentName", Agent: a, Text: text}); err == nil {
			t.Fatal("accepted an invalid name")
		}
	}
	if _, err := s.handle(t.Context(), request{Action: "agentName", Agent: "개발", Text: "다른 이름"}); err == nil {
		t.Fatal("accepted alias as agent ID")
	}
	v := run(t, s, request{Action: "view", Agent: a}).(view)
	if v.Profile["name"] != "루나" || v.Agents[0].Alias != "개발" {
		t.Fatal(v.Profile, v.Agents)
	}
	if other := run(t, s, request{Action: "view", Agent: b}).(view); other.Profile["name"] != "" {
		t.Fatal("name leaked across agents")
	}
}

type replies []llm.Message

type modelRecorder struct {
	models []string
}

func (m *modelRecorder) Chat(_ context.Context, req llm.ChatRequest) (*llm.ChatResponse, error) {
	m.models = append(m.models, req.Model)
	return &llm.ChatResponse{Choices: []llm.Choice{{Message: llm.Message{Role: llm.RoleAssistant, Content: "[]"}}}}, nil
}

func TestAgentModels(t *testing.T) {
	s := fixture(t, nil)
	recorder := &modelRecorder{}
	s.client = recorder
	s.cfg.LLM.Roles.MemoryModel = "global/review"
	a := run(t, s, request{Action: "create", Text: "A"}).(data)["Agent"].(string)
	b := run(t, s, request{Action: "create", Text: "B"}).(data)["Agent"].(string)
	models := q3.AgentModels{Chat: "studio/org/chat", Review: "group:reflect", Decisions: "judge-alias"}
	run(t, s, request{Action: "agentModels", Agent: a, AgentModels: &models})
	run(t, s, request{Action: "rename", Agent: a, Text: "renamed"})
	if _, err := s.handle(t.Context(), request{Action: "agentModels", Agent: a, AgentModels: &q3.AgentModels{Chat: "bad\nid"}}); err == nil {
		t.Fatal("accepted invalid models")
	}
	v := run(t, s, request{Action: "view", Agent: b}).(view)
	if v.Agents[0].Models != models || v.Agents[1].Models != (q3.AgentModels{}) || v.Model != "test/chat" {
		t.Fatal(v.Agents, v.Model)
	}
	check := func(id, action, override, want string) {
		t.Helper()
		recorder.models = nil
		run(t, s, request{Action: action, Agent: id, Text: "hello", Model: override})
		until(t, s, func(st status) bool { return !st.Busy })
		calls := 1
		if action == "send" {
			calls++ // Plain reply followed by a submission reminder.
		}
		if len(recorder.models) != calls || recorder.models[0] != want || recorder.models[calls-1] != want {
			t.Fatalf("%s %s: got %v, want %s", id, action, recorder.models, want)
		}
	}
	check(a, "send", "", models.Chat)
	check(a, "idle", "", models.Review)
	check(b, "send", "", "test/chat")
	check(b, "learn", "", "global/review")
	check(a, "send", "temp/chat", "temp/chat")
	check(a, "learn", "", models.Review)
	s.cfg.LLM.Roles.MemoryModel = ""
	run(t, s, request{Action: "agentModels", Agent: a, AgentModels: &q3.AgentModels{Chat: models.Chat}})
	check(a, "send", "", models.Chat)
	check(a, "idle", "", models.Chat)
	s.cfg.LLM.Roles.ChatModel = "new/global"
	run(t, s, request{Action: "agentModels", Agent: a, AgentModels: &q3.AgentModels{}})
	check(a, "send", "", "new/global")
}

func (r *replies) Chat(ctx context.Context, req llm.ChatRequest) (*llm.ChatResponse, error) {
	if n := len(req.Messages); n > 0 && strings.HasPrefix(req.Messages[n-1].Content, "Q3 response reminder") {
		// Legacy fixtures script one final answer per turn.
		return &llm.ChatResponse{Choices: []llm.Choice{{Message: llm.Message{Content: "ignored"}}}}, nil
	}
	if len(*r) == 0 {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	m := (*r)[0]
	*r = (*r)[1:]
	return &llm.ChatResponse{Choices: []llm.Choice{{Message: m}}}, nil
}

func call(name, args string) llm.Message {
	return llm.Message{ToolCalls: []llm.ToolCall{{ID: name, Type: llm.ToolTypeFunction, Function: llm.FunctionCall{Name: name, Arguments: args}}}}
}

func fixture(t *testing.T, messages replies) *Server {
	t.Helper()
	t.Setenv("Q3_SEARCH_DRIVER", "")
	t.Setenv("Q3_SEARCH_URL", "")
	dir, err := DataDirectory(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	state, err := q3.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	t.Cleanup(cancel)
	s := &Server{dir: dir, ctx: ctx, host: "127.0.0.1:8741", key: "test-key", state: state, client: &messages}
	s.cfg.LLM.Roles.ChatModel = "test/chat"
	return s
}

func run(t *testing.T, s *Server, r request) any {
	t.Helper()
	v, err := s.handle(t.Context(), r)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func until(t *testing.T, s *Server, want func(status) bool) status {
	t.Helper()
	for {
		got := run(t, s, request{Action: "status"}).(status)
		if got.Error != "" || s.ctx.Err() != nil {
			t.Fatalf("failed waiting for operation: %+v", got)
		}
		if want(got) {
			return got
		}
		time.Sleep(time.Millisecond)
	}
}

func TestWindowProgressBetweenTools(t *testing.T) {
	batch := call("ask_to_user", `{"question":"first?"}`)
	second := call("ask_to_user", `{"question":"second?"}`).ToolCalls[0]
	second.ID = "second"
	batch.ToolCalls = append(batch.ToolCalls, second)
	s := fixture(t, replies{batch, {Content: "finished"}})
	a := run(t, s, request{Action: "create", Text: "A"}).(data)["Agent"].(string)
	sent := run(t, s, request{Action: "send", Agent: a, Text: "begin"}).(status)
	wait := func(st status) bool { return st.Prompt != nil }
	first := until(t, s, wait)
	if !first.Busy || first.Window.Used == 0 || first.Window.Limit == 0 || first.Window.Model != "test/chat" {
		t.Fatal(first.Window)
	}
	answer := strings.Repeat("private-result", 256)
	run(t, s, request{Action: "answer", Agent: a, ID: first.Prompt.ID, Text: answer})
	next := until(t, s, wait)
	if next.Session != sent.Session || next.Prompt.Question != "second?" || next.Window.Used < first.Window.Used+len(answer)/4 {
		t.Fatalf("missing first result during batch: %+v -> %+v", first.Window, next.Window)
	}
	raw, err := json.Marshal(next)
	if err != nil || strings.Contains(string(raw), "private-result") {
		t.Fatal("tool body published with progress", err)
	}
	if len(next.Steps) != 2 || next.Steps[0].ExchangeID == "" || next.Steps[1].ExchangeID != "" {
		t.Fatal("expected only the first exchange to be ready")
	}
	lookup := request{Action: "questionExchange", Agent: a, Session: sent.Session, ID: next.Steps[0].ExchangeID}
	if got := run(t, s, lookup).(exchange); got.Question != "first?" || got.Answer != answer {
		t.Fatal("missing live question or answer")
	}
	for _, other := range []request{
		{Action: lookup.Action, Agent: "other", Session: lookup.Session, ID: lookup.ID},
		{Action: lookup.Action, Agent: a, Session: "other", ID: lookup.ID},
		{Action: lookup.Action, Agent: a, Session: lookup.Session, ID: "other"},
	} {
		if _, err := s.handle(t.Context(), other); err == nil {
			t.Fatal("accepted unrelated exchange lookup")
		}
	}
	secondAnswer := "Error: 이 문구를 그대로 써 줘.\n" + answer
	run(t, s, request{Action: "answer", Agent: a, ID: next.Prompt.ID, Text: secondAnswer})
	done := until(t, s, func(st status) bool { return !st.Busy })
	view := run(t, s, request{Action: "view", Agent: a, Session: sent.Session}).(view)
	if done.Window.Limit != 0 || view.Window.Used < next.Window.Used+len(answer)/4 {
		t.Fatalf("stale window after completion: %+v, %+v", done.Window, view.Window)
	}
	if _, err := s.handle(t.Context(), lookup); err == nil {
		t.Fatal("finished operation still exposed a live exchange")
	}
	steps := view.Messages[1].Steps
	if len(steps) != 2 || steps[0].Exchange == nil || *steps[0].Exchange != (exchange{"first?", answer}) ||
		steps[1].Exchange == nil || *steps[1].Exchange != (exchange{"second?", secondAnswer}) {
		t.Fatal("lost or mispaired exchanges on reload")
	}
}

func TestPrivateServer(t *testing.T) {
	s := fixture(t, nil)
	h := s.handler(http.NotFoundHandler())
	for _, bad := range []string{"host", "origin", "key", "method", ""} {
		r := httptest.NewRequest(http.MethodPost, "http://"+s.host+"/api", strings.NewReader(`{"Action":"view"}`))
		r.Header.Set("Origin", "http://"+s.host)
		r.Header.Set("Authorization", "Bearer "+s.key)
		want := http.StatusForbidden
		switch bad {
		case "host":
			r.Host = "elsewhere"
		case "origin":
			r.Header.Set("Origin", "http://elsewhere")
		case "key":
			r.Header.Del("Authorization")
		case "method":
			r.Method = http.MethodGet
		default:
			want = http.StatusOK
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want || strings.Contains(w.Body.String(), s.key) {
			t.Fatal(bad, w.Code, w.Body)
		}
	}
}

func TestScopedConversationAndConsent(t *testing.T) {
	cmd := "printf hello > example.txt"
	if runtime.GOOS == "windows" {
		cmd = "[IO.File]::WriteAllText((Join-Path (Get-Location) example.txt), 'hello')"
	}
	args, _ := json.Marshal(data{"command": cmd})
	for _, approved := range []bool{false, true} {
		s := fixture(t, replies{
			call("task_start", `{"objective":"test"}`), call("ask_to_user", `{"question":"which?"}`),
			call("run_command", string(args)),
			call("task_complete", `{"outcome":"succeeded","summary":"internal","reply":"끝"}`),
		})
		project := t.TempDir()
		a := run(t, s, request{Action: "create", Text: "개발"}).(data)["Agent"].(string)
		b := run(t, s, request{Action: "create", Text: "연구"}).(data)["Agent"].(string)
		run(t, s, request{Action: "rename", Agent: a, Text: "테스트"})
		if _, err := s.handle(t.Context(), request{Action: "send", Agent: a, Text: "secret", Project: s.dir}); err == nil {
			t.Fatal("allowed data folder")
		}
		sent := run(t, s, request{Action: "send", Agent: a, Project: project, Text: "시작"}).(status)
		promptReady := func(st status) bool { return st.Prompt != nil }
		ask := until(t, s, promptReady).Prompt
		if ask.Question != "which?" || ask.Tool != "" {
			t.Fatal(ask)
		}
		run(t, s, request{Action: "answer", Agent: a, ID: ask.ID, Text: "y"})
		live := until(t, s, promptReady)
		consent := live.Prompt
		if len(live.Steps) != 2 || live.Steps[0].State != "done" || live.Steps[1].State != "running" ||
			len(live.Steps[1].Details) != 1 || live.Steps[1].Details[0].Value != cmd {
			t.Fatal(live.Steps)
		}
		if consent.Tool != "run_command" || !strings.Contains(consent.Arguments, "example.txt") {
			t.Fatal(consent)
		}
		if _, err := s.handle(t.Context(), request{Action: "answer", Agent: b, ID: consent.ID, Approved: true}); err == nil {
			t.Fatal("accepted cross-agent approval")
		}
		if _, err := s.handle(t.Context(), request{Action: "answer", Agent: a, ID: ask.ID, Approved: true}); err == nil {
			t.Fatal("accepted stale approval")
		}
		run(t, s, request{Action: "answer", Agent: a, ID: consent.ID, Text: "y", Approved: approved})
		until(t, s, func(st status) bool { return !st.Busy })
		contents, err := os.ReadFile(filepath.Join(project, "example.txt"))
		if approved && string(contents) != "hello" || !approved && !errors.Is(err, os.ErrNotExist) {
			t.Fatal(approved, err, string(contents))
		}
		v := run(t, s, request{Action: "view", Agent: a, Session: sent.Session}).(view)
		if v.Pending || len(v.Messages) != 2 || v.Messages[1].Text != "끝" || v.Agents[0].Alias != "테스트" {
			t.Fatalf("%+v", v)
		}
		steps := v.Messages[1].Steps
		if len(steps) != 2 || steps[0].Tool != "ask_to_user" || steps[1].Tool != "run_command" || (steps[1].State == "done") != approved {
			t.Fatalf("%+v", v)
		}
		if live.Steps[1].State != "running" || len(steps[1].Details) != 1 || steps[1].Details[0] != live.Steps[1].Details[0] ||
			!approved && !strings.Contains(steps[1].Result, "거절") {
			t.Fatal(live.Steps, steps)
		}
		other := run(t, s, request{Action: "view", Agent: b, Session: sent.Session}).(view)
		if len(other.Messages)+len(other.Sessions) != 0 {
			t.Fatal("cross-agent session")
		}
	}
}

func TestStopAndResume(t *testing.T) {
	s := fixture(t, replies{call("ask_to_user", `{"question":"test"}`), {Content: "완료"}})
	id := run(t, s, request{Action: "create", Text: "개발"}).(data)["Agent"].(string)
	op := run(t, s, request{Action: "send", Agent: id, Text: "질문"}).(status)
	until(t, s, func(st status) bool { return st.Prompt != nil })
	run(t, s, request{Action: "stop", Agent: id, ID: op.ID})
	done := func(st status) bool { return !st.Busy }
	until(t, s, done)
	r := request{Action: "view", Agent: id, Session: op.Session}
	paused := run(t, s, r).(view)
	if !paused.Pending || len(paused.Messages) != 2 || paused.Messages[1].Role != "tool" || len(paused.Messages[1].Steps) != 1 ||
		paused.Messages[1].Steps[0].State != "failed" {
		t.Fatal("lost interrupted turn", paused.Messages)
	}
	if pair := paused.Messages[1].Steps[0].Exchange; pair == nil || pair.Question != "test" || pair.Answer != "" {
		t.Fatal("interruption must not appear as a user answer", pair)
	}
	run(t, s, request{Action: "resume", Agent: id, Session: op.Session})
	until(t, s, done)
	v := run(t, s, r).(view)
	if v.Pending || len(v.Messages) != 2 || v.Messages[1].Text != "완료" || len(v.Messages[1].Steps) != 1 {
		t.Fatal(v.Messages)
	}
}
