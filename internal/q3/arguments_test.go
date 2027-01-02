package q3

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	llm "github.com/snowmerak/q/v3/pkg/llm"
	"github.com/snowmerak/q/v3/pkg/task"
)

func TestToolArgumentChoices(t *testing.T) {
	l := testLoop(t)
	l.Library = &Library{}
	choices := map[string][]string{
		"remember.key":          {"name", "address", "style", "relationship", "preference"},
		"remember.basis":        {"explicit", "inferred"},
		"task_complete.outcome": {"succeeded", "blocked"},
		"search_archive.kind":   {"archive", "knowledge"},
	}
	for _, def := range l.definitions() {
		for key, prop := range def.Function.Parameters["properties"].(object) {
			k := def.Function.Name + "." + key
			if want, ok := choices[k]; ok {
				got, _ := prop.(object)["enum"].([]string)
				if !slices.Equal(want, got) {
					t.Fatal(k, got)
				}
				delete(choices, k)
			}
		}
	}
	if len(choices) > 0 {
		t.Fatal("missing tool fields", choices)
	}
}

func TestRememberCorrectsInvalidKeysBeforeApproval(t *testing.T) {
	for _, mode := range []string{"keys", "values", "same"} {
		t.Run(mode, func(t *testing.T) {
			l := testLoop(t)
			l.Model = "mock/chat"
			const user = "앞으로 한 줄씩 교정해줘"
			c := &promptClient{}
			for i, key := range []string{"editing_preference", "edit_style", "preference.editing_style", "preference"} {
				value := "한 줄씩 교정"
				if i < 3 && mode != "keys" {
					key = "editing_style"
				}
				if i < 3 && mode == "values" {
					value += fmt.Sprint(i)
				}
				c.script = append(c.script, calls("remember", string(promptJSON(object{"key": key, "value": value, "basis": "explicit", "quote": "한 줄씩 교정해줘"}))))
			}
			c.script = append(c.script, llm.Message{Content: "done"})
			l.Client = c
			approvals := 0
			l.Approve = func(name, raw string) (bool, error) {
				approvals++
				if len(l.Agent.Facts) != 0 || name != "remember" || !strings.Contains(raw, `"key":"preference"`) {
					t.Fatal("invalid or premature write")
				}
				return true, nil
			}
			if err := l.Turn(t.Context(), user); err != nil {
				t.Fatal(err)
			}
			if len(c.requests) != 6 || approvals != 1 || len(l.Agent.Facts) != 1 || l.Agent.Profile("general")["preference"] != "한 줄씩 교정" {
				t.Fatal(approvals, l.Agent.Facts)
			}
			for i := 1; i <= 3; i++ {
				m := c.requests[i].Messages
				last := m[len(m)-1]
				if !strings.Contains(last.Content, `key="preference"`) || (last.Role == llm.RoleUser) != (i == 3) {
					t.Fatal(i, last)
				}
				checkPrefix(t, c.requests[i-1], c.requests[i])
			}
			if len(l.Session.Prompt.Nudges) != 1 {
				t.Fatal(l.Session.Prompt.Nudges)
			}
		})
	}
}

func TestInvalidArgumentsNeverAskOrExecute(t *testing.T) {
	l := testLoop(t)
	l.Session.Project = t.TempDir()
	l.Tools = task.NewRegistry(task.RegistryDeps{})
	l.Library = &Library{}
	l.AutoSkills = true
	l.Session.Objective = "review"
	l.Ask = func(string) (string, error) { t.Fatal("asked invalid question"); return "", nil }
	l.Approve = func(name, raw string) (bool, error) { t.Fatalf("invalid %s reached approval", name); return false, nil }
	for _, tc := range []struct{ name, raw, reason string }{
		{"remember", `{"key":"name","basis":"inferred","value":"가","quote":"가"}`, "explicit"},
		{"remember", `{"key":"address","basis":"explicit","value":"나","quote":"가"}`, "explicit"},
		{"remember", `{"key":"preference","basis":"explicit","value":"x","quote":"나"}`, "quote"},
		{"remember", `{"key":"style","basis":"maybe","value":"x","quote":"가"}`, "inferred"},
		{"remember", `{"key":"style","basis":"explicit","value":"` + strings.Repeat("가", 171) + `","quote":"가"}`, "512"},
		{"remember", `{"key":"name","basis":"explicit","value":"가","quote":"가","extra":1}`, "unknown argument"},
		{"task_complete", `{"outcome":"ok","summary":"x","reply":"done"}`, "blocked"},
		{"ask_to_user", `{"question":" "}`, "question"},
		{"search_archive", `{"kind":"skill","query":"test"}`, "knowledge"},
		{"search_skills", `{"query":" "}`, "query"},
		{"get_archive_record", `{"id":"missing"}`, "search_archive"},
		{"get_skill", `{"id":"missing"}`, "search_skills"},
		{"get_skill_resource", `{"id":"missing","path":"../a","cursor":"0"}`, "relative path"},
		{"response_read", `{"start_line":4,"end_line":3}`, "range"},
		{"response_edit", `{"start_anchor":"bad","new_content":"test"}`, "LINE#HASH"},
		{"response_edit", `{"start_anchor":"1#ZJ"}`, "new_content"},
		{"run_command", `{"command":"echo ok","cwd":false}`, "string"},
		{"run_command", `{"command":"echo ok","timeout_ms":-1}`, "at least"},
		{"run_command", `{"command":" "}`, "command"},
		{"run_command", `{"command":"echo ok","async":"true"}`, "boolean"},
		{"cmd_status", `{"command_id":"c","offset":-2}`, "-1"},
		{"wait", `{"command_id":"c","seconds":61}`, "60"},
		{"browser_run", `{"args":["open",null]}`, "strings"},
		{"loom_read", `{"id":"not-an-id"}`, "loom://"},
		{"loom_inspect", `{"id":42}`, "string"},
		{"loom_eval", `{"id":"bad","script":" "}`, "script"},
	} {
		_, err := l.invoke(t.Context(), calls(tc.name, tc.raw).ToolCalls[0], "가", true)
		if err == nil || !strings.Contains(err.Error(), tc.reason) {
			t.Errorf("%s: got %v, expected %s", tc.name, err, tc.reason)
		}
	}
	if l.Session.Objective != "review" || len(l.Agent.Facts) != 0 {
		t.Fatal("side effects")
	}
	l.guard.mode = "always"
	if _, err := l.invoke(t.Context(), calls("run_command", `{"async":true}`).ToolCalls[0], "가", true); err == nil || !strings.Contains(err.Error(), "requires command") {
		t.Fatal("always mode skipped validation", err)
	}
}

func TestProjectShellReplacesFileTools(t *testing.T) {
	l := testLoop(t)
	l.Session.Project = t.TempDir()
	l.Session.Objective = "test"
	l.Tools = task.NewRegistry(task.RegistryDeps{})
	l.Approve = func(name, raw string) (bool, error) {
		t.Fatalf("retired tool reached approval: %s", name)
		return false, nil
	}
	defs := l.definitions()
	available := func(name string) bool {
		return slices.ContainsFunc(defs, func(d llm.Tool) bool { return d.Function.Name == name })
	}
	for _, name := range []string{"read_file", "write_file", "edit_file", "list_directory", "create_directory", "move_path", "copy_path", "remove_path", "search_files"} {
		if _, ok := l.Tools.Lookup(name); ok || available(name) {
			t.Errorf("%s still registered", name)
		}
		if _, err := l.invoke(t.Context(), calls(name, "{}").ToolCalls[0], "test", true); err == nil || !strings.Contains(err.Error(), "tool unavailable") {
			t.Error(name, err)
		}
	}
	for _, name := range []string{"run_command", "cmd_status", "wait", "browser_run", "response_read", "response_edit", "response_write"} {
		if !available(name) {
			t.Error("missing", name)
		}
	}
}

func TestRememberDenialAndClarification(t *testing.T) {
	l := testLoop(t)
	l.Session.Clarifications = []string{"call me snow"}
	c := calls("remember", `{"key":"address","basis":"explicit","value":"snow","quote":"call me snow"}`).ToolCalls[0]
	l.Approve = func(string, string) (bool, error) { return false, nil }
	if _, err := l.invoke(t.Context(), c, "hello", true); err == nil || len(l.Agent.Facts) != 0 {
		t.Fatal("denied memory recorded")
	}
	l.Approve = func(string, string) (bool, error) { return true, nil }
	if _, err := l.invoke(t.Context(), c, "hello", true); err != nil || l.Agent.Profile("general")["address"] != "snow" {
		t.Fatal("clarification rejected", err)
	}
}
