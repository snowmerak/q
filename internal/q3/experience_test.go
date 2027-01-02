package q3

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	llm "github.com/snowmerak/q/v3/pkg/llm"
	"github.com/snowmerak/q/v3/pkg/task"
)

func TestCommandEvidenceWithReadback(t *testing.T) {
	l := testLoop(t)
	l.Session.Project = t.TempDir()
	l.Session.Pending = true
	l.Session.Objective = "check"
	l.guard.mode = "always"
	manager := task.NewCommandManager(30 * time.Second)
	defer manager.Close()
	l.Tools = task.NewRegistry(task.RegistryDeps{Commands: manager})
	run := func(name string, args object) string {
		t.Helper()
		value, err := l.invoke(t.Context(), calls(name, string(promptJSON(args))).ToolCalls[0], "", true)
		if err != nil || strings.HasPrefix(value, "tool failed:") {
			t.Fatal(name, value, err)
		}
		return value
	}
	if err := os.WriteFile(filepath.Join(l.Session.Project, "example.txt"), []byte("before"), 0600); err != nil {
		t.Fatal(err)
	}
	run("read_file", object{"path": "example.txt"})
	var launch struct {
		ID string `json:"command_id"`
	}
	raw := run("run_command", object{"command": "echo private-content > example.txt"})
	if err := json.Unmarshal([]byte(raw), &launch); err != nil || launch.ID == "" {
		t.Fatal(err, raw)
	}
	run("wait", object{"command_id": launch.ID, "seconds": 20})
	run("cmd_status", object{"command_id": launch.ID})
	run("read_file", object{"path": "example.txt"})
	if summary := l.Session.Execution.review(); summary == nil || summary.Summary != "shell exit 0 → read_file observed changed content" {
		t.Fatal(summary)
	}
}

func TestExecutionValueLifecycle(t *testing.T) {
	l := testLoop(t)
	project := t.TempDir()
	scope := Scope(project)
	l.Session.Project = project
	l.Tools = task.NewRegistry(task.RegistryDeps{})
	l.guard.mode = "always"
	const lesson = "변경이 없으면 적용 대상을 재확인한다"
	for i, file := range []string{"private-one.txt", "private-one.txt", "private-two.txt"} {
		path := filepath.Join(project, file)
		if err := os.WriteFile(path, []byte("private-before\r\n"), 0600); err != nil {
			t.Fatal(err)
		}
		read := calls("read_file", string(promptJSON(object{"path": file})))
		edit := func(text string) llm.Message {
			return calls("edit_file", string(promptJSON(object{"path": file, "start_anchor": task.FormatLineAnchors([]string{"private-before"}, 1), "new_content": text})))
		}
		sequence := script{
			calls("task_start", `{"objective":"private-task"}`), read, edit("private-before"), edit("private-after"), read,
		}
		// A host observation can be reviewed without a proposed rule.
		if i != 2 {
			sequence = append(sequence, calls("propose_value", string(promptJSON(object{"principle": lesson}))))
		}
		sequence = append(sequence, calls("task_complete", `{"summary":"private-summary","outcome":"succeeded","reply":"private-answer"}`))
		l.Client = &sequence
		if err := l.Turn(t.Context(), "교정해 줘"); err != nil {
			t.Fatal(err)
		}
		if data, err := os.ReadFile(path); err != nil || string(data) != "private-after\n" {
			t.Fatal(err, string(data))
		}
		if l.Session.Execution != nil || len(l.Agent.Facts) != 0 {
			t.Fatal("execution contaminated profile")
		}
		event := l.Agent.Learning.Queue[0].Events[0]
		rec := event.Execution
		if rec == nil || !strings.Contains(rec.Summary, "edit_file unchanged → edit_file changed content → read_file matched written bytes") ||
			(i != 2) != (rec.Proposal == lesson) || strings.Contains(string(promptJSON(event)), "private-") {
			t.Fatalf("bad evidence %+v", rec)
		}
		// Reopen the real queue, including the candidate, before reviewing.
		st, err := Load(l.Dir)
		if err != nil {
			t.Fatal(err)
		}
		l.State, l.Agent, l.Session = st, st.Agents[0], st.Agents[0].Sessions[0]
		claim := Claim{Kind: "value", Source: "execution", Turn: event.Turn, Quote: "execution", Text: lesson, Proof: "fake"}
		replies := script{{Content: string(promptJSON([]Claim{claim}))}}
		if i == 2 {
			replies = append(replies, llm.Message{Content: `[{"kind":"value","id":null,"text":"변경이 없으면 적용 대상을 재확인한다","evidence":[0,1]}]`})
		}
		l.Client = &replies
		if err = l.Reflect(t.Context(), "idle"); err != nil {
			t.Fatal(err)
		}
		b := l.Agent.Learning.Books[scope]
		if b.Observations[0].Proof == "fake" || len(l.Agent.Facts) != 0 {
			t.Fatal("untrusted claim")
		}
		if i < 2 && (len(b.Observations) != 1 || len(b.Values) != 0) {
			t.Fatal("duplicate evidence promoted", b)
		}
	}
	traits := l.Agent.Character(scope)
	if len(traits) != 1 || traits[0].Text != lesson || len(traits[0].Evidence) != 2 || !strings.HasPrefix(traits[0].Evidence[0], "도구 실행") || len(l.Agent.Character("general")) != 0 {
		t.Fatal(traits)
	}
	if err := l.Agent.DeleteSession(l.Session.ID); err != nil {
		t.Fatal(err)
	}
	if got := l.Agent.Character(scope); len(got) != 1 || len(got[0].Evidence) != 0 {
		t.Fatal("forgot wrong data", got)
	}
}

func TestProposalAndExecutionBoundaries(t *testing.T) {
	l := testLoop(t)
	s := l.Session
	s.Pending = true
	propose := calls("propose_value", `{"principle":"always use python"}`).ToolCalls[0]
	if _, err := l.invoke(t.Context(), propose, "", true); err == nil {
		t.Fatal("no active task")
	}
	s.Objective = "test"
	s.observeExecution("run_command", toolArguments{Command: "python private.py"}, task.ToolOutput{Command: &task.CommandObservation{ID: "job"}})
	for _, c := range []task.CommandObservation{{ID: "other", Done: true}, {ID: "job"}} {
		s.observeExecution("wait", toolArguments{}, task.ToolOutput{Content: "private", Command: &c})
	}
	if _, err := l.invoke(t.Context(), propose, "", true); err == nil {
		t.Fatal("no completion")
	}
	for range 2 {
		s.observeExecution("wait", toolArguments{}, task.ToolOutput{Content: "private", Command: &task.CommandObservation{ID: "job", Done: true, ExitCode: 1}})
	}
	if rec, err := l.invoke(t.Context(), propose, "", true); err != nil || !strings.Contains(rec, "Not adopted") {
		t.Fatal(rec, err)
	}
	e := s.Execution.review()
	if e.Summary != "python exit 1" || strings.Contains(string(promptJSON(e)), "private") {
		t.Fatal(e)
	}
	j := &Review{Events: []Event{{Turn: "t", User: "hello", Execution: e}}}
	for _, bad := range []Claim{
		{Turn: "t", Kind: "value", Text: "x", Quote: e.Proposal, Source: "execution"},
		{Turn: "t", Kind: "preference", Text: "x", Quote: "execution", Source: "execution"},
		{Turn: "t", Kind: "persona", Text: "x", Quote: "execution", Source: "execution"},
		{Turn: "t", Kind: "value", Text: "x", Quote: "hello", Source: "user_checked"},
	} {
		if _, err := checkClaims(j, []Claim{bad}); err == nil {
			t.Fatal("unsupported evidence accepted", bad)
		}
	}
	j.Events[0].Execution = nil
	if _, err := checkClaims(j, []Claim{{Turn: "t", Kind: "value", Text: "x", Quote: "execution", Source: "execution", Proof: e.ID}}); err == nil {
		t.Fatal("forged proof accepted")
	}
	if err := l.Cancel(); err != nil || s.Execution != nil || l.Agent.NeedsReview() {
		t.Fatal("cancellation leaked evidence", err)
	}
}

func TestEditNoChangePreservesLineEndings(t *testing.T) {
	l := testLoop(t)
	dir := t.TempDir()
	l.Session.Project = dir
	l.Session.Pending = true
	l.Session.Objective = "edit"
	l.Tools = task.NewRegistry(task.RegistryDeps{})
	l.guard.mode = "always"
	if err := os.WriteFile(filepath.Join(dir, "x"), []byte("a\r\n"), 0600); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(object{"path": "x", "start_anchor": task.FormatLineAnchors([]string{"a"}, 1), "new_content": "a"})
	result, err := l.invoke(t.Context(), calls("edit_file", string(raw)).ToolCalls[0], "", true)
	if err != nil || !strings.HasPrefix(result, "No content change.") {
		t.Fatal(result, err)
	}
	if data, err := os.ReadFile(filepath.Join(dir, "x")); err != nil || string(data) != "a\r\n" {
		t.Fatal("rewrote identical file", err)
	}
}
