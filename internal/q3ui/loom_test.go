package q3ui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestLoomStepDuringFirstTurnAndAfterReload(t *testing.T) {
	cmd := "cat example.txt"
	if runtime.GOOS == "windows" {
		cmd = "[Console]::OutputEncoding = [Text.Encoding]::UTF8; Get-Content -Raw -Encoding UTF8 -LiteralPath example.txt"
	}
	args, _ := json.Marshal(data{"command": cmd})
	s := fixture(t, replies{
		call("task_start", `{"objective":"read"}`),
		call("run_command", string(args)),
		call("ask_to_user", `{"question":"continue?"}`),
		call("task_complete", `{"outcome":"succeeded","summary":"private","reply":"ok"}`),
	})
	project := t.TempDir()
	body := strings.Repeat("한글🙂", 8500)
	if err := os.WriteFile(filepath.Join(project, "example.txt"), []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	agent := run(t, s, request{Action: "create", Text: "qa"}).(data)["Agent"].(string)
	op := run(t, s, request{Action: "send", Agent: agent, Project: project, Text: "read"}).(status)
	wait := func(st status) bool { return st.Prompt != nil || !st.Busy }
	consent := until(t, s, wait)
	if consent.Prompt == nil || consent.Prompt.Tool != "run_command" {
		t.Fatal(consent)
	}
	run(t, s, request{Action: "answer", Agent: agent, ID: consent.Prompt.ID, Approved: true})
	live := until(t, s, wait)
	if live.Prompt == nil || len(live.Steps) != 2 || live.Steps[0].Loom == "" {
		t.Fatal(live)
	}
	check := func(steps []step) {
		raw, err := json.Marshal(steps)
		if err != nil || strings.Contains(string(raw), "한글") || steps[0].Loom != live.Steps[0].Loom {
			t.Fatal("unexpected preview or missing reference", err)
		}
	}
	check(live.Steps)
	r := request{Action: "loom", Agent: agent, Session: op.Session, ID: live.Steps[0].Loom}
	wrong := r
	wrong.Project = t.TempDir()
	if _, err := s.handle(t.Context(), wrong); err == nil {
		t.Fatal("accepted mismatched live project")
	}
	var text strings.Builder
	for {
		page := run(t, s, r).(data)
		chunk, ok := page["Preview"].(string)
		if !ok || !utf8.ValidString(chunk) || len(chunk) > 32<<10 || len(chunk) == 0 || page["Next"] != r.Offset+len(chunk) {
			t.Fatal("bad page", r.Offset, len(chunk))
		}
		text.WriteString(chunk)
		if page["More"] != true {
			break
		}
		r.Offset = page["Next"].(int)
	}
	var command struct{ Output string }
	if r.Offset == 0 || json.Unmarshal([]byte(text.String()), &command) != nil || strings.TrimSpace(command.Output) != body {
		t.Fatal("lost content between pages")
	}
	run(t, s, request{Action: "answer", Agent: agent, ID: live.Prompt.ID, Text: "ok"})
	until(t, s, func(st status) bool { return !st.Busy })
	v := run(t, s, request{Action: "view", Agent: agent, Session: op.Session}).(view)
	check(v.Messages[1].Steps)
	if run(t, s, r).(data)["Preview"] == nil {
		t.Fatal("lost artifact after completion")
	}
	r.Session = ""
	if run(t, s, r).(data)["Preview"] != nil {
		t.Fatal("read project data in general chat")
	}
}

func TestLoomInputAndEmbeddedReferences(t *testing.T) {
	const id = "0123456789abcdef0123456789abcdef"
	for _, name := range []string{"loom_read", "loom_inspect", "loom_eval"} {
		st := describeCall(call(name, `{"id":"loom://`+id+`"}`).ToolCalls[0], "running")
		st.finish("done", "private")
		if st.Loom != id {
			t.Fatal(st)
		}
	}
	st := describeCall(call("read_file", `{"path":"a.md"}`).ToolCalls[0], "running")
	st.finish("done", "1#ZZ:loom://"+id)
	if st.Loom != "" {
		t.Fatal("linked URI from file body")
	}
}
