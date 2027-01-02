package q3

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	llm "github.com/snowmerak/q/v3/pkg/llm"
)

type measuredClient struct{ calls int }

func (c *measuredClient) Chat(context.Context, llm.ChatRequest) (*llm.ChatResponse, error) {
	c.calls++
	if c.calls == 1 {
		return &llm.ChatResponse{}, nil
	}
	return &llm.ChatResponse{Choices: []llm.Choice{{Message: llm.Message{Content: "ok"}}}, Usage: llm.Usage{PromptTokens: 8, CompletionTokens: 3, TotalTokens: 11}}, nil
}
func TestUsageCompactRecover(t *testing.T) {
	dir := t.TempDir()
	st, _ := Load(dir)
	a, _ := st.Create("label")
	s, _ := a.Session("", "")
	c := &measuredClient{}
	l := Loop{Agent: a, Session: s, State: st, Client: c, Model: "m", Output: io.Discard}
	if err := l.Turn(t.Context(), "a"); err != nil {
		t.Fatal(err)
	}
	// Initial empty reply, successful retry, then the plain-answer reminder.
	if len(s.Usage) != 1 || s.Usage[0].Failed != 1 || s.Usage[0].Calls != 3 || s.Usage[0].Reported != 2 || s.Window.Used <= 0 {
		t.Fatal(s.Usage)
	}
	if err := l.Turn(t.Context(), "b"); err != nil {
		t.Fatal(err)
	}
	if err := l.Compact(t.Context()); err != nil {
		t.Fatal(err)
	}
	if s.Digest.Through != 2 || len(s.History) != 4 || s.Usage[1].Kind != "compact" || a.Usage[0].Total != 44 {
		t.Fatal(s.Digest, s.Usage)
	}
	s.Pending = true
	s.Executing = "write_file"
	s.Objective = "test"
	msg := calls("write_file", "{}")
	msg.Role = llm.RoleAssistant
	s.History = append(s.History, msg)
	if l.Recover("") == nil {
		t.Fatal("missing user report")
	}
	if err := l.Recover("file already written"); err != nil {
		t.Fatal(err)
	}
	restored, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	s = restored.Agents[0].Sessions[0]
	if !s.Pending || s.Objective != "test" || s.Executing != "" || !strings.Contains(s.History[5].Content, "already written") {
		t.Fatal(s)
	}
}
func TestWorkspaceRulesAndSkills(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	dir := t.TempDir()
	project, err := Project(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	st, _ := Load(dir)
	a, _ := st.Create("label")
	s, _ := a.Session("", project)
	l := Loop{Agent: a, Session: s, State: st, Dir: dir, AutoSkills: true}
	put := func(rel, body string) {
		path := filepath.Join(project, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	put("AGENTS.md", "root-guidance")
	put("src/AGENTS.md", "nested-guidance")
	put(".qignore", ".agents/skills/private/\n")
	put(".agents/skills/private/SKILL.md", "hidden")
	put(".agents/skills/go/SKILL.md", "Go guide")
	put(".agents/skills/go/examples/a", "example")
	l.loadGuidance()
	call := calls("run_command", `{"cwd":"src","command":"echo ok"}`).ToolCalls
	if !strings.Contains(l.system().Content, "root-guidance") || !l.newRules(call) || l.newRules(call) || !strings.Contains(l.system().Content, "nested-guidance") {
		t.Fatal("rule loading")
	}
	if err := l.discover(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(a.Docs) != 1 {
		t.Fatalf("discovered %d", len(a.Docs))
	}
	for _, d := range a.Docs {
		if body, err := l.resource(d, "examples/a", "0"); err != nil || body != "example" {
			t.Fatal(body, err)
		}
		if _, err := l.resource(d, "../private/SKILL.md", "0"); err == nil {
			t.Fatal("escaped skill")
		}
	}
	put(".agents/skills/go/examples/long", strings.Repeat("가", 4096)+"끝")
	for _, d := range a.Docs {
		if v, err := l.resource(d, "examples/long", "4096"); err != nil || v != "끝" {
			t.Fatal(v, err)
		}
	}
	put(".agents/skills/go/SKILL.md", "updated")
	if err := l.discover(t.Context()); err != nil || len(a.Docs) != 1 || len(a.Revisions) != 1 {
		t.Fatal(err, a.Docs)
	}
}
