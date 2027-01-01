package q3

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"

	llm "github.com/snowmerak/q/v3/pkg/llm"
	"github.com/snowmerak/q/v3/pkg/task"
)

func TestDraftResumeEditAndSubmit(t *testing.T) {
	l := testLoop(t)
	l.Model = "test/chat"
	var output bytes.Buffer
	l.Output = &output
	l.Approve = func(string, string) (bool, error) { t.Fatal("internal draft requested approval"); return false, nil }
	m := calls("response_write", `{"content":"first\nprivate draft"}`)
	m.ResponseModel = "test/chat"
	m.ResponseOutput = []json.RawMessage{json.RawMessage(`{"text":"private draft"}`)}
	c := &promptClient{script: script{
		calls("task_start", `{"objective":"compose"}`), {Content: "작업 중입니다."}, m,
		calls("response_append", `{"content":"\nlast"}`),
		calls("response_read", `{"start_line":2,"end_line":2}`),
	}}
	l.Client = c
	if err := l.Turn(t.Context(), "써줘"); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatal(err)
	}
	anchor := task.FormatLineAnchors([]string{"private draft"}, 2)
	read := c.requests[len(c.requests)-1].Messages
	if !strings.Contains(read[len(read)-1].Content, anchor) || strings.Contains(read[len(read)-1].Content, "first") || strings.Contains(string(promptJSON(l.Session.History)), "private draft") || strings.Contains(string(promptJSON(l.Session.Prompt)), "private draft") {
		t.Fatal("draft read was unavailable or exposed")
	}
	if output.String() != "작업 중입니다.\n" {
		t.Fatal(output.String())
	}
	st, err := Load(l.Dir)
	if err != nil {
		t.Fatal(err)
	}
	l.State, l.Agent, l.Session = st, st.Agents[0], st.Agents[0].Sessions[0]
	if l.Session.Draft == nil || l.Session.Draft.Text != "first\nprivate draft\nlast" {
		t.Fatal("missing pending draft")
	}
	c.script = script{
		calls("response_edit", string(promptJSON(object{"start_anchor": anchor, "new_content": "changed"}))),
		calls("response_edit", string(promptJSON(object{"start_anchor": anchor, "new_content": "stale"}))),
		calls("response_submit", "{}"),
		calls("response_submit", `{"content":"duplicate"}`),
		calls("task_complete", `{"outcome":"succeeded","summary":"done"}`),
	}
	if err := l.Turn(t.Context(), ""); err != nil {
		t.Fatal(err)
	}
	if output.String() != "작업 중입니다.\nfirst\nchanged\nlast\n" || l.Session.Pending || l.Session.Submitted || l.Session.Draft != nil || l.Session.Objective != "" {
		t.Fatal(output.String(), l.Session)
	}
	restored, err := Load(l.Dir)
	if err != nil {
		t.Fatal(err)
	}
	data := string(promptJSON(restored))
	if strings.Contains(data, "private draft") || strings.Contains(data, "duplicate") || !strings.Contains(data, "stale start_anchor") {
		t.Fatal("draft escaped its lifetime, or edit was not checked")
	}
	count := 0
	for i, m := range l.Session.History {
		if l.Session.IsSubmittedAnswer(i) {
			count++
			if m.Content != "first\nchanged\nlast" {
				t.Fatal(m)
			}
		}
	}
	if count != 1 || len(l.Agent.Facts) != 0 || len(l.Agent.Docs) != 3 {
		t.Fatal("submission was not recorded exactly once", count, len(l.Agent.Docs))
	}
}

func TestDirectSubmitAndLegacyPlain(t *testing.T) {
	for _, m := range []llm.Message{{Content: "안녕"}, calls("response_submit", `{"content":"안녕"}`)} {
		l := testLoop(t)
		l.Client = &script{m}
		var out bytes.Buffer
		l.Output = &out
		if err := l.Turn(t.Context(), "hi"); err != nil || out.String() != "안녕\n" || l.Session.Pending || len(l.Agent.Docs) != 2 {
			t.Fatal(err, out.String())
		}
	}
}

func TestPlainResponseReminder(t *testing.T) {
	const plain = "먼저 답했어요."
	for _, tt := range []struct {
		name       string
		follow     llm.Message
		submitted  bool
		correction string
	}{
		{"confirm", calls("response_submit", "{}"), true, ""},
		{"same", calls("response_submit", `{"content":"먼저 답했어요."}`), true, ""},
		{"correct", calls("response_submit", `{"content":"정정합니다."}`), true, "정정합니다.\n"},
		{"plain again", llm.Message{Content: "ignore this"}, false, ""},
		{"wrong tool", calls("task_start", `{"objective":"ignore this"}`), false, ""},
		{"blank", calls("response_submit", `{"content":"  "}`), false, ""},
		{"empty", llm.Message{}, false, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			l := testLoop(t)
			l.Model = "mock/chat"
			var out bytes.Buffer
			l.Output = &out
			c := &promptClient{script: script{{Content: plain}, tt.follow}}
			l.Client = c
			l.Progress = func(phase, value string) {
				if phase == "confirm" && out.String() != plain+"\n" {
					t.Fatal("plain answer was delayed")
				}
				if value == "ignore this" {
					t.Fatal("reminder output leaked into preview")
				}
			}
			if err := l.Turn(t.Context(), "hi"); err != nil {
				t.Fatal(err)
			}
			if len(c.requests) != 2 || out.String() != plain+"\n"+tt.correction || l.Session.Pending || l.Session.Objective != "" {
				t.Fatal(len(c.requests), out.String())
			}
			checkPrefix(t, c.requests[0], c.requests[1])
			m := c.requests[1].Messages
			if m[len(m)-1].Content != plainNudge || m[len(m)-2].Content != plain {
				t.Fatal("missing reminder")
			}
			h := l.Session.History
			if (len(h) >= 4 && h[3].Content == submittedReceipt) != tt.submitted {
				t.Fatalf("unexpected submission: %+v", h)
			}
			if strings.Contains(string(promptJSON(l.Agent)), plainNudge) {
				t.Fatal("host instructions became evidence")
			}
		})
	}
}

func TestPlainResponseReminderExcludesACPAndDirectSubmission(t *testing.T) {
	for _, acp := range []bool{true, false} {
		l := testLoop(t)
		l.ACP = acp
		m := calls("response_submit", `{"content":"ok"}`)
		if acp {
			m = llm.Message{Content: "ok"}
		}
		c := &promptClient{script: script{m}}
		l.Client = c
		if err := l.Turn(t.Context(), "hi"); err != nil || len(c.requests) != 1 {
			t.Fatal(err, len(c.requests))
		}
	}
}

func TestPlainResponseDuringTask(t *testing.T) {
	l := testLoop(t)
	c := &promptClient{script: script{
		calls("task_start", `{"objective":"check"}`),
		{Content: "checked"},
		calls("response_submit", "{}"),
		calls("task_complete", `{"outcome":"succeeded","summary":"verified"}`),
	}}
	l.Client = c
	var out bytes.Buffer
	l.Output = &out
	if err := l.Turn(t.Context(), "check"); err != nil || len(c.requests) != 4 || out.String() != "checked\n" || l.Session.Pending {
		t.Fatal(err, out.String())
	}
	m := c.requests[2].Messages
	if m[len(m)-1].Content != completionNudge || !strings.Contains(completionNudge, "response_submit") {
		t.Fatal("missing task reminder")
	}
}

func TestDraftCancellationAndCompaction(t *testing.T) {
	l := testLoop(t)
	l.Model = "test/chat"
	l.Session.History = []llm.Message{{Role: llm.RoleUser, Content: "older"}, {Role: llm.RoleAssistant, Content: "older reply"}}
	c := &promptClient{script: script{calls("response_write", `{"content":"hidden text"}`), calls("response_read", "{}")}}
	l.Client = c
	if err := l.Turn(t.Context(), "compose"); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatal(err)
	}
	c.script = script{{Content: `{"previous_work":["older"]}`}}
	if err := l.Compact(t.Context()); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(promptJSON(c.requests[len(c.requests)-1])), "hidden text") || l.Session.Draft == nil {
		t.Fatal("compression exposed or erased a draft")
	}
	if err := l.Cancel(); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(promptJSON(l.State)), "hidden text") || l.Session.Draft != nil {
		t.Fatal("cancel kept draft")
	}
}

func TestSubmitBoundaries(t *testing.T) {
	l := testLoop(t)
	for _, m := range []llm.Message{calls("response_submit", "{}"), calls("response_append", `{"content":"a"}`), calls("response_write", `{"content":null}`), calls("response_read", `{"start_line":0}`)} {
		if _, err := l.invoke(t.Context(), m.ToolCalls[0], "", true); err == nil {
			t.Fatal("invalid arguments accepted", m)
		}
	}
	if _, err := l.invoke(t.Context(), calls("response_submit", `{"content":"answer"}`).ToolCalls[0], "", false); err == nil || l.Session.Submitted {
		t.Fatal("submitted a batch")
	}
}
