package q3

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	llm "github.com/snowmerak/q/v3/pkg/llm"
)

func testLoop(t *testing.T) *Loop {
	t.Helper()
	dir := t.TempDir()
	st, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	a, err := st.Create("private label")
	if err != nil {
		t.Fatal(err)
	}
	s, err := a.Session("", "")
	if err != nil {
		t.Fatal(err)
	}
	return &Loop{Dir: dir, State: st, Agent: a, Session: s, Client: &script{}, ReviewModel: "memory", Output: io.Discard}
}

func recordChoice(t *testing.T, l *Loop, quote string) llm.Message {
	t.Helper()
	l.Client = &script{{Content: "알겠어요"}}
	if err := l.Turn(t.Context(), quote); err != nil {
		t.Fatal(err)
	}
	turn := l.Session.TurnID
	b, err := json.Marshal([]Claim{
		{Turn: turn, Kind: "style", Text: "검증 결과 먼저", Quote: quote},
		{Turn: turn, Kind: "value", Text: "직접 검증이 중요하다", Quote: quote},
	})
	if err != nil {
		t.Fatal(err)
	}
	return llm.Message{Content: string(b)}
}

type memoryTestClient struct {
	latency time.Duration
	reply   string
	req     llm.ChatRequest
}

func (c *memoryTestClient) Chat(ctx context.Context, req llm.ChatRequest) (*llm.ChatResponse, error) {
	c.req = req
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(c.latency):
		return &llm.ChatResponse{Choices: []llm.Choice{{Message: llm.Message{Content: c.reply}}}}, nil
	}
}

func TestReviewCallTimeout(t *testing.T) {
	l := testLoop(t)
	l.ReviewWindow = 131072
	synctest.Test(t, func(t *testing.T) {
		j := &Review{}
		var claims []Claim
		c := &memoryTestClient{latency: 29 * time.Minute, reply: "[]"}
		l.Client = c
		if err := l.reviewCall(t.Context(), j, extractPrompt, nil, &claims); err != nil {
			t.Fatal(err)
		}
		if c.req.MaxTokens == nil || *c.req.MaxTokens <= 8192 || *c.req.MaxTokens >= l.ReviewWindow {
			t.Fatalf("unexpected review budget: %v", c.req.MaxTokens)
		}
		c.latency = 31 * time.Minute
		start := time.Now()
		err := l.reviewCall(t.Context(), j, editPrompt, nil, &claims)
		if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) != 30*time.Minute {
			t.Fatalf("second call returned %v after %s", err, time.Since(start))
		}
	})
}

func TestReviewEvidenceAndRestart(t *testing.T) {
	l := testLoop(t)
	ctx := t.Context()
	l.Session.Project = "one"
	scope := Scope("one")
	first := recordChoice(t, l, "검증 결과부터")
	l.Client = &script{first}
	if err := l.Reflect(ctx, "idle"); err != nil {
		t.Fatal(err)
	}
	a := l.Agent
	b := a.Learning.Books[scope]
	if len(b.Values) != 0 || len(b.Observations) != 2 || len(a.Profile(scope)) != 0 {
		t.Fatal("single experience adopted")
	}
	if err := l.Reflect(ctx, "idle"); err != nil || len(a.Learning.History) != 1 {
		t.Fatal("empty queue invoked")
	}
	second := recordChoice(t, l, "결과 먼저 보여줘")
	l.Client = &script{second}
	if err := l.Reflect(ctx, "explicit"); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatal(err)
	}
	st, err := Load(l.Dir)
	if err != nil {
		t.Fatal(err)
	}
	a = st.Agents[0]
	j := a.Learning.Queue[0]
	if !j.Extracted || j.Calls != 2 || j.Start != 3 || j.End != 4 {
		t.Fatalf("bad checkpoint %+v", j)
	}
	l.State, l.Agent, l.Session = st, a, a.Sessions[0]
	l.Client = &script{{Content: `[{"id":null,"text":"wrong","evidence":[0,0]}]`}, {Content: `[{"id":null,"text":"검증 후 판단","evidence":[0,1]}]`}}
	if err = l.Reflect(ctx, "idle"); err != nil {
		t.Fatal(err)
	}
	b = a.Learning.Books[scope]
	if len(b.Observations) != 4 || len(b.Changes) != 1 || len(b.Values) != 1 || b.Values[0].Text != "검증 후 판단" || !slices.Equal(b.Changes[0].Edits[0].Evidence, []int{3, 1}) || a.Learning.History[1].Calls != 4 {
		t.Fatalf("bad revision %+v", b)
	}
	if a.Profile(scope)["style"] != "검증 결과 먼저" || !strings.Contains(l.system().Content, "검증 후 판단") {
		t.Fatal("not incorporated")
	}
	l.Session.Project = "two"
	if strings.Contains(l.system().Content, "검증 후 판단") || len(a.Profile("general")) != 0 {
		t.Fatal("project leaked")
	}
	l.Session.Project = "one"
	third := recordChoice(t, l, "다른 결과부터")
	id := b.Values[0].ID
	l.Client = &script{third, {Content: `[{"id":"` + id + `","evidence":[0,1]}]`}, {Content: `[{"id":"` + id + `","text":"검증 가능할 때 직접 확인","evidence":[0,1]}]`}}
	if err = l.Reflect(ctx, "explicit"); err != nil {
		t.Fatal(err)
	}
	st, err = Load(l.Dir)
	if err != nil {
		t.Fatal(err)
	}
	b = st.Agents[0].Learning.Books[scope]
	if len(b.Changes) != 2 || b.Changes[1].Before[0].Text != "검증 후 판단" || b.Values[0].ID != id || b.Values[0].Text != "검증 가능할 때 직접 확인" {
		t.Fatal("revision history")
	}
}

func TestRepeatedObservationDoesNotTriggerAnEditRound(t *testing.T) {
	l := testLoop(t)
	for _, input := range []string{"환불이 막혔어", "환불이   막혔어"} {
		msg := recordChoice(t, l, input)
		l.Client = &script{msg}
		if err := l.Reflect(t.Context(), "idle"); err != nil {
			t.Fatal(err)
		}
	}
	count := 0
	for _, c := range l.Agent.Learning.Books["general"].Observations {
		if c.Kind == "value" {
			count++
		}
	}
	if count != 1 || l.Agent.Learning.History[1].Calls != 1 {
		t.Fatal("counted repeated report as new evidence")
	}
}

func TestOnlyIndependentUserReportsCanChangeValues(t *testing.T) {
	l := testLoop(t)
	old := Claim{Turn: "old", Kind: "value", Text: "advice", Quote: "do this"}
	report := Claim{Turn: "new", Kind: "value", Text: "user feedback", Quote: "I found a bug", Source: "user"}
	j := &Review{Claims: []Claim{report}}
	b := &Book{Observations: []Claim{old}}
	// A legacy observation without verified provenance cannot corroborate a
	// new claim. There should be no model call with only one valid report.
	if _, edits, err := l.consolidate(t.Context(), j, b); err != nil || len(edits) > 0 {
		t.Fatal("used legacy summary", err)
	}
	var edits []Decision
	if err := json.Unmarshal([]byte(`[{"id":null,"text":"change","evidence":[0,1]}]`), &edits); err != nil {
		t.Fatal(err)
	}
	duplicate := report
	duplicate.Turn = "other"
	duplicate.Quote = "I  found a bug"
	for _, untrusted := range []Claim{old, duplicate} {
		if _, err := l.validateEdits(j, b, edits, []Claim{report, untrusted}, 1); err == nil {
			t.Fatalf("accepted %+v", untrusted)
		}
	}
}

func TestReviewBoundaryAndQuote(t *testing.T) {
	l := testLoop(t)
	l.Client = &script{calls("task_start", `{"objective":"verify"}`), {Content: "still working"}}
	if err := l.Turn(t.Context(), "run"); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatal(err)
	}
	if l.Agent.Idle() || l.Reflect(t.Context(), "idle") == nil || len(l.Agent.Learning.Queue) > 0 {
		t.Fatal("review interrupted task")
	}
	l.Client = &script{calls("task_complete", `{"outcome":"succeeded","summary":"tested","reply":"확인했어"}`)}
	if err := l.Turn(t.Context(), ""); err != nil {
		t.Fatal(err)
	}
	j := &l.Agent.Learning.Queue[0]
	if j.Boundary != "task_complete" || len(j.Events) != 1 || j.Events[0].User != "run" {
		t.Fatalf("unexpected segment %+v", j)
	}
	claim := Claim{Turn: l.Session.TurnID, Kind: "value", Text: "test first", Quote: "run"}
	if _, err := checkClaims(j, []Claim{claim}); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []Claim{
		{Turn: claim.Turn, Kind: "value", Text: "test first", Quote: "tested", Source: "user"},
		{Turn: claim.Turn, Kind: "value", Text: "guess", Quote: "still working"},
		{Turn: "unknown", Kind: "value", Text: "guess", Quote: "run"},
		{Turn: claim.Turn, Kind: "name", Text: "name", Quote: "run"},
	} {
		if _, err := checkClaims(j, []Claim{bad}); err == nil {
			t.Fatal("unsupported evidence", bad)
		}
	}
	j.Calls = 120
	if err := l.Reflect(t.Context(), "idle"); err != nil || l.Agent.Learning.History[0].Status != "partial" {
		t.Fatal("budget not enforced", err)
	}
	if err := l.Turn(t.Context(), "cancel me"); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatal(err)
	}
	if err := l.Cancel(); err != nil || l.Agent.NeedsReview() {
		t.Fatal("cancelled turn learned")
	}
}

func TestReviewBudgetAndCorrection(t *testing.T) {
	l := testLoop(t)
	l.ReviewWindow = 2048
	input := strings.Repeat("자전거", 1000)
	l.Client = &script{{Content: "확인"}}
	if err := l.Turn(t.Context(), input); err != nil {
		t.Fatal(err)
	}
	if estimate(l.Session.OpenEvents) > l.ReviewWindow*45/100 || l.Session.History[0].Content != input {
		t.Fatal("source damaged or input too large")
	}
	a := recordChoice(t, l, "결과 먼저")
	b := recordChoice(t, l, "결과부터")
	if _, err := l.Agent.Remember(&Session{TurnID: "correction"}, "이유부터", "style", "이유부터", "이유부터", true); err != nil {
		t.Fatal(err)
	}
	l.Client = &script{{Content: "[]"}, {Content: "[]"}}
	if err := l.Reflect(t.Context(), "idle"); err != nil {
		t.Fatal(err)
	}
	// Simulate delayed extraction of the two earlier choices.
	var claims []Claim
	for _, m := range []llm.Message{a, b} {
		var items []Claim
		if err := json.Unmarshal([]byte(m.Content), &items); err != nil {
			t.Fatal(err)
		}
		claims = append(claims, items[0])
	}
	l.applyPreferences(&Review{Receipt: Receipt{Scope: "general"}, Claims: claims, Events: []Event{{Turn: claims[0].Turn, User: claims[0].Quote}, {Turn: claims[1].Turn, User: claims[1].Quote}}})
	if l.Agent.Profile("general")["style"] != "이유부터" || len(l.Agent.Facts) != 1 {
		t.Fatal("overwrote correction")
	}
}

func TestReviewPartialKeepsValidatedEvidence(t *testing.T) {
	l := testLoop(t)
	a := recordChoice(t, l, "first")
	b := recordChoice(t, l, "second")
	l.Client = &script{{Content: a.Content[:len(a.Content)-1] + "," + b.Content[1:]}, {Content: "bad"}, {Content: "bad"}, {Content: "bad"}}
	if err := l.Reflect(t.Context(), "idle"); err != nil {
		t.Fatal(err)
	}
	history := l.Agent.Learning.History
	book := l.Agent.Learning.Books["general"]
	if len(history) != 1 || history[0].Status != "partial" || history[0].Calls != 4 || len(book.Observations) != 4 || len(book.Values) != 0 || l.Agent.NeedsReview() {
		t.Fatal("unbounded retry or lost evidence")
	}
}
