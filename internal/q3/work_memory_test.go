package q3

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	llm "github.com/snowmerak/q/v3/pkg/llm"
)

func TestWorkCheckpointAcrossResume(t *testing.T) {
	l := testLoop(t)
	l.Model = "mock/chat"
	l.Approve = func(string, string) (bool, error) { t.Fatal("session work prompted for approval"); return false, nil }
	l.Ask = func(string) (string, error) { return "keep originals", nil }
	c := &promptClient{script: script{
		calls("task_start", `{"objective":"proofread"}`),
		calls("ask_to_user", `{"question":"replace original?"}`),
		calls("memory_set_active_work", `{"description":"chapter one","next_action":"read"}`),
		calls("memory_complete_work", `{"work_id":"w1","result":"finished chapter one","next_work":"review line 13"}`),
		calls("memory_record_fact", `{"fact":"draft","source":"file"}`),
		calls("memory_record_fact", `{"fact_id":"f3","fact":"revised draft","source":"revision 2"}`),
		calls("memory_checkpoint", `{"expected_revision":4}`),
	}}
	l.Client = c
	if err := l.Turn(t.Context(), "edit, without deleting"); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatal(err)
	}
	s := l.Session
	if s.confirmedThrough() != len(s.History) || s.Work.Revision != 5 || len(s.Work.Active) != 1 || len(s.Work.Previous) != 1 || len(s.Work.Facts) != 1 || len(l.Agent.Facts) > 0 {
		t.Fatalf("%+v", s.Work)
	}
	for i := 1; i < len(c.requests); i++ {
		checkPrefix(t, c.requests[i-1], c.requests[i])
	}
	for _, m := range []llm.Message{
		calls("memory_record_fact", `{"fact":"stale","expected_revision":2}`),
		calls("memory_complete_work", `{"work_id":"w1","result":"again"}`),
		calls("memory_checkpoint", `{"expected_revision":5}`),
	} {
		if _, err := l.invoke(t.Context(), m.ToolCalls[0], "", false); err == nil || s.Work.Revision != 5 {
			t.Fatal("invalid transition", m)
		}
	}
	st, err := Load(l.Dir)
	if err != nil {
		t.Fatal(err)
	}
	l.State, l.Agent, l.Session = st, st.Agents[0], st.Agents[0].Sessions[0]
	s = l.Session
	if s.confirmedThrough() != len(s.History) {
		t.Fatal("lost coverage on reload", s.Work)
	}
	s.History[0].Content = "edited"
	if s.confirmedThrough() != 0 {
		t.Fatal("trusted changed transcript")
	}
	s.History[0].Content = "edit, without deleting"
	s.History = appendPair(s.History, "read_file", "{}", strings.Repeat("가", 2200))
	if err = l.Compact(t.Context()); err != nil {
		t.Fatal(err)
	}
	if s.Compactions[0].Calls != 0 || s.Compactions[0].Mode != "checkpoint" || s.Digest.Through != s.Work.Through {
		t.Fatal(s.Compactions)
	}
	req := priorChat(t, l)
	for _, want := range []string{"edit, without deleting", "proofread", "replace original?", "keep originals", "revised draft", "review line 13", "finished chapter one"} {
		if !strings.Contains(string(promptJSON(req.Messages)), want) {
			t.Fatal("missing", want)
		}
	}
	other, err := l.Agent.Session("", "")
	if err != nil || other.Work.Revision != 0 {
		t.Fatal("work leaked into another session")
	}
	// The next compression has an uncovered delta. Only that segment may
	// reach the detached model, even if the old cache key is still usable.
	s.Digest = Digest{}
	s.Prompt = nil
	s.History = append(s.History, llm.Message{Role: llm.RoleAssistant, Content: "new delta"}, llm.Message{Role: llm.RoleUser, Content: "keep this"})
	c.script = script{{Content: `{"previous_work":["delta"]}`}}
	l.checkpointPrompt(t.Context())
	s.Prompt.ToolDigest = toolDigest(l.definitions())
	if err := l.Compact(t.Context()); err != nil {
		t.Fatal(err)
	}
	last := c.requests[len(c.requests)-1]
	body := string(promptJSON(last.Messages))
	if len(last.Tools) > 0 || strings.Contains(body, "edit, without deleting") || strings.Contains(body, "keep this") || !strings.Contains(body, "new delta") {
		t.Fatal("wrong incremental range", body)
	}
}

func TestNoContextReplayAfterPartialStream(t *testing.T) {
	l := testLoop(t)
	l.Progress = func(string, string) {}
	for _, piece := range []llm.Message{{Content: "started"}, calls("task_start", `{"objective":"task"}`)} {
		c := &testChatStream{pieces: []llm.Choice{{Message: piece}, {FinishReason: "context_limit"}}}
		l.Client = c
		if _, err := l.complete(t.Context(), llm.ChatRequest{}); err == nil || errors.Is(err, errContextLimit) {
			t.Fatal("retried partial stream", err)
		}
	}
}

func TestWorkProjectionKeepsLiveState(t *testing.T) {
	w := workState{Revision: 11, Active: []workItem{{ID: "w1", Text: "next step"}}, Facts: []workItem{{ID: "f2", Text: "confirmed"}}, Previous: []workItem{{ID: "w3", Text: strings.Repeat("가", 5000)}}}
	small := w.view(300)
	if !small.Partial || len(small.Previous) != 0 || len(small.Active) != 1 || len(small.Facts) != 1 || small.Revision != 11 || len(w.view(9000).Previous) != 1 {
		t.Fatal("work projection lost state")
	}
}

func TestCheckpointMergeAndRepair(t *testing.T) {
	old := `{"current_request":["edit"],"active_work":["draft"],"facts":["original"]}`
	got := mergeSummary(old, "```json\n{\"active_work\":[],\"previous_work\":\"done\",}\n```")
	sections, ok := parseSections(got)
	if !ok || len(sections["active_work"]) != 0 || strings.Join(sections["facts"], "") != "original" || strings.Join(sections["previous_work"], "") != "done" {
		t.Fatal(got)
	}
	for _, bad := range []string{`{"facts":23}`, `{"facts":`, `{}`, `{"unrelated":["x"]}`, "plain replacement"} {
		if mergeSummary(got, bad) != "" {
			t.Fatal("ignored invalid summary", bad)
		}
	}
}

func TestRetainedSkillAndRequestProjection(t *testing.T) {
	l := testLoop(t)
	s := l.Session
	l.Agent.Docs["sk"] = Document{ID: "sk", Kind: "skill", Scope: "general", Source: "edit/SKILL.md"}
	s.History = []llm.Message{{Role: llm.RoleUser, Content: "first exact request"}}
	s.History = appendPair(s.History, "get_skill", `{"id":"sk"}`, "skill body")
	s.History = appendPair(s.History, "get_skill_resource", `{"id":"sk","path":"help","cursor":"0"}`, "help body")
	s.History = appendPair(s.History, "get_skill", `{"id":"sk"}`, "skill body")
	s.History = append(s.History, llm.Message{Role: llm.RoleUser, Content: "next task"})
	l.Client = &script{{Content: `{"facts":["ok"]}`}}
	if err := l.Compact(t.Context()); err != nil {
		t.Fatal(err)
	}
	s.History = appendPair(s.History, "get_skill", `{"id":"sk"}`, "skill body")
	s.History = appendPair(s.History, "get_skill_resource", `{"id":"sk","path":"help","cursor":"0"}`, "new version")
	original := string(promptJSON(s.History))
	msgs := l.replay(len(s.History), false)
	text := string(promptJSON(msgs))
	if !completeGroups(msgs) || len(s.RetainedSkills) != 2 || strings.Count(text, "skill body") != 1 || !strings.Contains(text, "Unchanged skill") || !strings.Contains(text, "new version") || !strings.Contains(text, "first exact request") || original != string(promptJSON(s.History)) {
		t.Fatal(text)
	}
	short := string(promptJSON(l.replay(len(s.History), true)))
	if !strings.Contains(short, "skill body") || strings.Contains(short, "Unchanged skill") {
		t.Fatal("dangling reference")
	}
	delete(l.Agent.Docs, "sk")
	if strings.Contains(string(promptJSON(l.replay(len(s.History), false))), "help body") {
		t.Fatal("deleted skill retained")
	}
}

type overflowChat struct {
	requests    []llm.ChatRequest
	rejectAgain bool
}

func (c *overflowChat) Chat(_ context.Context, r llm.ChatRequest) (*llm.ChatResponse, error) {
	c.requests = append(c.requests, r)
	var m llm.Message
	switch len(c.requests) {
	case 1:
		m = calls("task_start", `{"objective":"check"}`)
	case 2:
		m = calls("ask_to_user", `{"question":"which file?"}`)
	case 3:
		return nil, errors.New("context_length_exceeded")
	case 4:
		m = llm.Message{Content: `{"previous_work":["checked"]}`}
	default:
		if c.rejectAgain {
			return nil, errors.New("context_length_exceeded")
		}
		m = calls("task_complete", `{"outcome":"succeeded","summary":"done","reply":"ok"}`)
	}
	return &llm.ChatResponse{Choices: []llm.Choice{{Message: m}}}, nil
}

func TestContextLimitRetriesOnlyRejectedChat(t *testing.T) {
	for _, again := range []bool{false, true} {
		l := testLoop(t)
		l.Model = "mock/model"
		s := l.Session
		s.History = []llm.Message{{Role: llm.RoleUser, Content: "old request"}, {Role: llm.RoleAssistant, Content: strings.Repeat("가", 2800)}}
		c := &overflowChat{rejectAgain: again}
		l.Client = c
		count := 0
		l.Ask = func(string) (string, error) { count++; return "abc.txt", nil }
		err := l.Turn(t.Context(), "new request")
		if (err != nil) != again || s.Pending != again || len(c.requests) != 5 || count != 1 || len(c.requests[3].Tools) > 0 || len(s.Compactions) != 1 {
			t.Fatalf("err %v, asked %d, requests %d, compactions %+v", err, count, len(c.requests), s.Compactions)
		}
		if !completeGroups(c.requests[4].Messages) || !strings.Contains(string(promptJSON(c.requests[4].Messages)), "abc.txt") {
			t.Fatal("missing original tool result")
		}
	}
}

func TestPreflightAndCalibration(t *testing.T) {
	l := testLoop(t)
	l.Model = "mock/chat"
	s := l.Session
	s.History = []llm.Message{{Role: llm.RoleUser, Content: "earlier"}, {Role: llm.RoleAssistant, Content: "done"}, {Role: llm.RoleUser, Content: "active"}}
	r := priorChat(t, l)
	local := s.Window.Used
	l.observePrompt(r, 12900)
	if got := l.predicted(local+100, r.Tools); got != 13000 || l.predicted(local+100, nil) != local+100 {
		t.Fatal(got)
	}
	m := calls("read_file", "{}")
	m.Role = llm.RoleAssistant
	l.record(m)
	l.record(llm.Message{Role: llm.RoleTool, ToolCallID: "c", Content: "unique result " + strings.Repeat("가", 1500)})
	if l.reserved == nil || s.Digest.Through != 0 {
		t.Fatal("input not reserved before append")
	}
	c := &promptClient{script: script{{Content: "summary"}}}
	l.Client = c
	next, err := l.request(t.Context())
	if err != nil || len(c.requests) != 1 || strings.Contains(string(promptJSON(c.requests[0].Messages)), "unique result") || !strings.Contains(string(promptJSON(next.Messages)), "unique result") || s.Calibration.Actual != 0 {
		t.Fatal(err, s.Compactions)
	}
}
