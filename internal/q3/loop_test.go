package q3

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	llm "github.com/snowmerak/q/v3/pkg/llm"
)

func TestManualNameAndChatCorrectionsShareProfile(t *testing.T) {
	dir := t.TempDir()
	st, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	a, err := st.Create("private-label")
	if err != nil {
		t.Fatal(err)
	}
	s := &Session{TurnID: "first", Project: "project"}
	if _, err := a.Remember(s, "넌 루나", "name", "루나", "넌 루나", true); err != nil {
		t.Fatal(err)
	}
	if err := st.SetName(a, "  하루  "); err != nil {
		t.Fatal(err)
	}
	if err := st.SetName(a, "하루"); err != nil {
		t.Fatal(err)
	}
	st, err = Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	a = st.Lookup("private-label")
	if len(a.Facts) != 2 || a.Facts[0].Active || !a.Facts[1].Explicit || len(a.Sessions) != 0 {
		t.Fatalf("unexpected manual edit: %+v", a.Facts)
	}
	l := Loop{Agent: a, Session: s}
	prompt := l.system().Content
	if !strings.Contains(prompt, `"name":"하루"`) || strings.Contains(prompt, a.Alias) || strings.Contains(prompt, "루나") {
		t.Fatal(prompt)
	}
	s.TurnID = "next"
	if _, err := a.Remember(s, "이제 넌 별이야", "name", "별", "넌 별이야", true); err != nil {
		t.Fatal(err)
	}
	if a.Profile("general")["name"] != "별" || a.Facts[1].Active {
		t.Fatal("chat correction did not replace the manual name")
	}
}

type script []llm.Message

func (m *script) Chat(_ context.Context, _ llm.ChatRequest) (*llm.ChatResponse, error) {
	if len(*m) == 0 {
		return nil, io.ErrUnexpectedEOF
	}
	next := (*m)[0]
	*m = (*m)[1:]
	return &llm.ChatResponse{Choices: []llm.Choice{{Message: next}}}, nil
}
func calls(name, args string) llm.Message {
	return llm.Message{ToolCalls: []llm.ToolCall{{ID: "c", Type: llm.ToolTypeFunction, Function: llm.FunctionCall{Name: name, Arguments: args}}}}
}
func TestReplayEmptyDirectoryListing(t *testing.T) {
	l := testLoop(t)
	batch := calls("list_directory", `{"path":"."}`)
	batch.Role = llm.RoleAssistant
	other := calls("read_file", `{"path":"empty.txt"}`).ToolCalls[0]
	other.ID = "read"
	batch.ToolCalls = append(batch.ToolCalls, other)
	l.Session.History = []llm.Message{
		{Role: llm.RoleUser, Content: "check"},
		batch,
		{Role: llm.RoleTool, ToolCallID: "read"},
		{Role: llm.RoleTool, ToolCallID: "c"},
	}
	msgs := l.messagesFrom(1)
	if msgs[2].Content != "" || !strings.Contains(msgs[3].Content, "Directory read succeeded. 0 entries") || l.Session.History[3].Content != "" {
		t.Fatalf("unexpected replay: %+v", msgs[2:])
	}
	l.Session.History[3].Content = "file\tempty.txt"
	if got := l.messagesFrom(1)[3].Content; got != "file\tempty.txt" {
		t.Fatalf("overwrote listing: %q", got)
	}
}

func TestRecoverBoundary(t *testing.T) {
	dir := t.TempDir()
	store, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	a, err := store.Create("label")
	if err != nil {
		t.Fatal(err)
	}
	s, err := a.Session("", "")
	if err != nil {
		t.Fatal(err)
	}
	first := script{calls("task_start", `{"objective":"check"}`), {Content: "Checking…"}}
	loop := Loop{State: store, Agent: a, Session: s, Client: &first, Output: io.Discard}
	if err := loop.Turn(t.Context(), "run checks"); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatal(err)
	}
	restored, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	a = restored.Lookup("label")
	s, err = a.Session(s.ID, "")
	if err != nil || !s.Pending || s.Objective != "check" {
		t.Fatal("lost active boundary")
	}
	second := script{calls("task_start", `{"objective":"replace"}`), calls("task_complete", `{"outcome":"invalid"}`), calls("task_complete", `{"outcome":"blocked","summary":"missing input","reply":"입력이 필요해"}`)}
	loop = Loop{State: restored, Agent: a, Session: s, Client: &second, Output: io.Discard}
	if err = loop.Turn(t.Context(), ""); err != nil {
		t.Fatal(err)
	}
	if s.Objective != "" || s.Pending || s.LastOutcome != "blocked" || len(second) != 0 {
		t.Fatal("invalid completion")
	}
	if !strings.Contains(s.History[5].Content, "Error:") {
		t.Fatal("accepted nested task")
	}
}

func TestCompletionNudgeAfterResume(t *testing.T) {
	l := testLoop(t)
	var output bytes.Buffer
	l.Output = &output
	l.Client = &script{
		calls("task_start", `{"objective":"check"}`),
		{Content: "폴더를 읽을 수 있어요."},
	}
	if err := l.Turn(t.Context(), "읽을 수 있어?"); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatal(err)
	}
	st, err := Load(l.Dir)
	if err != nil {
		t.Fatal(err)
	}
	l.State, l.Agent = st, st.Lookup(l.Agent.Alias)
	l.Session, err = l.Agent.Session(l.Session.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	s := l.Session
	for range 2 {
		req, err := l.request(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		last := req.Messages[len(req.Messages)-1]
		if len(req.Messages) != len(s.History)+2 || last.Role != llm.RoleUser || !strings.Contains(last.Content, "task_complete") {
			t.Fatalf("missing or repeated completion nudge: %+v", req.Messages)
		}
	}
	l.Client = &script{calls("task_complete", `{"outcome":"succeeded","summary":"checked","reply":""}`)}
	if err := l.Turn(t.Context(), ""); err != nil {
		t.Fatal(err)
	}
	if s.Pending || s.Objective != "" || s.LastOutcome != "succeeded" || output.String() != "폴더를 읽을 수 있어요.\n" {
		t.Fatal("did not close exactly once", output.String())
	}
	if len(s.History) != 6 || len(l.Agent.Docs) != 2 || l.Agent.Learning.Queue[0].Events[0].User != "읽을 수 있어?" {
		t.Fatal("nudge leaked into conversation, archive or review")
	}
}

func TestCompletionNudgeOnlyAfterStandaloneText(t *testing.T) {
	l := testLoop(t)
	s := l.Session
	s.History = []llm.Message{{Role: llm.RoleUser, Content: "start"}, {Role: llm.RoleAssistant, Content: "hello"}}
	check := func() {
		t.Helper()
		req, err := l.request(t.Context())
		if err != nil || len(req.Messages) != len(s.History)+1 {
			t.Fatalf("unexpected nudge: %+v, %v", req.Messages, err)
		}
	}
	check()
	s.Objective = "check"
	s.History[1].ToolCalls = calls("list_directory", `{"path":"."}`).ToolCalls
	check()
	s.History = append(s.History, llm.Message{Role: llm.RoleTool, ToolCallID: "c", Content: "done"})
	check()
}

func TestCompletionNudgePreservesUserTurnDuringCompaction(t *testing.T) {
	l := testLoop(t)
	l.ChatWindow = 10000
	l.Session.Objective = "verify"
	l.Session.History = []llm.Message{
		{Role: llm.RoleUser, Content: "previous"},
		{Role: llm.RoleAssistant, Content: strings.Repeat("가", 10000)},
		{Role: llm.RoleUser, Content: "check the project"},
		{Role: llm.RoleAssistant, Content: "checking"},
	}
	req, err := l.request(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	m := req.Messages
	if l.Session.Digest.Through != 2 || len(m) != 4 || m[1].Content != "check the project" || m[2].Content != "checking" || m[3].Content != completionNudge {
		t.Fatal("compaction lost the active turn or its reminder")
	}
}

func TestCompletionSeparatesReplyAndEvidence(t *testing.T) {
	l := testLoop(t)
	var output bytes.Buffer
	l.Output = &output
	complete := calls("task_complete", `{"outcome":"succeeded","summary":"검증 권고함","reply":"한 번 더 확인해 봐."}`)
	complete.Content = "검증 권고함"
	l.Client = &script{
		calls("task_start", `{"objective":"verify"}`),
		calls("task_complete", `{"outcome":"succeeded","summary":"검증 권고함"}`),
		complete,
	}
	if err := l.Turn(t.Context(), "어떻게 할까?"); err != nil {
		t.Fatal(err)
	}
	if output.String() != "한 번 더 확인해 봐.\n" {
		t.Fatal(output.String())
	}
	h := l.Session.History
	if h[len(h)-1].Role != llm.RoleAssistant || h[len(h)-1].Content != "한 번 더 확인해 봐." {
		t.Fatal("missing assistant response")
	}
	if len(l.Agent.Learning.Queue) != 1 {
		t.Fatal("wrong task count")
	}
	for _, d := range l.Agent.Docs {
		if strings.Contains(d.Text, "권고함") {
			t.Fatal("internal summary archived as an answer")
		}
	}
	for _, q := range []string{"검증 권고함", "한 번 더 확인해 봐."} {
		if _, err := checkClaims(&l.Agent.Learning.Queue[0], []Claim{{Turn: l.Session.TurnID, Kind: "value", Text: "확인", Quote: q, Source: "user"}}); err == nil {
			t.Fatal("assistant text admitted", q)
		}
	}
}

func TestNamesAndEvidence(t *testing.T) {
	store, err := Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a, err := store.Create("first")
	if err != nil {
		t.Fatal(err)
	}
	s := &Session{TurnID: "t1", Project: "project"}
	if _, err = a.Remember(s, "안녕", "name", "루나", "루나", true); err == nil {
		t.Fatal("accepted unsupported name")
	}
	if _, err = a.Remember(s, "넌 루나", "name", "루나", "넌 루나", true); err != nil {
		t.Fatal(err)
	}
	if err = store.Rename(a, "other"); err != nil {
		t.Fatal(err)
	}
	if a.Profile("general")["name"] != "루나" {
		t.Fatal("alias changed name")
	}
	for _, quote := range []string{"결과 먼저", "결과 먼저"} {
		if _, err = a.Remember(s, quote, "style", "results first", quote, false); err != nil {
			t.Fatal(err)
		}
	}
	if a.Profile(Scope(s.Project))["style"] != "" {
		t.Fatal("duplicate evidence")
	}
	s.TurnID = "t2"
	if _, err = a.Remember(s, "결과부터", "style", "results first", "결과부터", false); err != nil {
		t.Fatal(err)
	}
	if a.Profile(Scope(s.Project))["style"] != "results first" || a.Profile("general")["style"] != "" {
		t.Fatal("preference scope")
	}
}

func TestChunkPositions(t *testing.T) {
	body := strings.Repeat("테스트🚀 go code.\n", 350)
	var reconstructed string
	offset := 0
	for _, d := range chunks("skill", "general", "source", body) {
		if d.Offset != offset || len([]rune(d.Text)) > 2048 {
			t.Fatal("invalid chunk range")
		}
		reconstructed += d.Text
		offset += len([]rune(d.Text))
	}
	if body != reconstructed {
		t.Fatal("lost source text")
	}
}
