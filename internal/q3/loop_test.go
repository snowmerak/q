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
