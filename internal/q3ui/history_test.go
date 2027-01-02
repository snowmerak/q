package q3ui

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/snowmerak/q/v3/internal/q3"
	llm "github.com/snowmerak/q/v3/pkg/llm"
)

func TestHistoryPagesAndRestore(t *testing.T) {
	s := fixture(t, nil)
	a, _ := s.state.Create("one")
	b, _ := s.state.Create("two")
	session, _ := b.Session("", t.TempDir())
	for i := range 105 {
		session.History = append(session.History, llm.Message{Role: llm.RoleUser, Content: fmt.Sprint(i)}, call("run_command", `{"command":"echo ok"}`), llm.Message{Role: llm.RoleTool, ToolCallID: "run_command", Content: "ok"}, llm.Message{Role: llm.RoleAssistant, Content: "answer"})
	}
	if err := s.state.Save(); err != nil {
		t.Fatal(err)
	}
	run(t, s, request{Action: "view", Agent: b.ID, Session: session.ID, Remember: true})
	s.position = chatPosition{}
	v := run(t, s, request{Action: "restore"}).(view)
	if v.Agent != b.ID || v.Project != session.Project || v.SelectedSession != session.ID || len(v.Messages) != 48 || v.Earlier == 0 {
		t.Fatalf("restore %s %s %d", v.Agent, v.SelectedSession, len(v.Messages))
	}
	if _, err := s.handle(t.Context(), request{Action: "olderMessages", Agent: a.ID, Session: session.ID, Offset: v.Earlier}); err == nil {
		t.Fatal("cross-agent pagination")
	}
	lines := v.Messages
	for cursor := v.Earlier; cursor > 0; {
		p := run(t, s, request{Action: "olderMessages", Agent: b.ID, Session: session.ID, Offset: cursor}).(messagePage)
		if p.Earlier >= cursor || len(p.Messages) > 48 {
			t.Fatal("invalid page")
		}
		lines = append(p.Messages, lines...)
		cursor = p.Earlier
	}
	if len(lines) != 210 {
		t.Fatal(len(lines))
	}
	for i := range 105 {
		if lines[i*2].Text != fmt.Sprint(i) || len(lines[i*2+1].Steps) != 1 || lines[i*2+1].Steps[0].State != "done" {
			t.Fatal(i)
		}
	}
	if err := b.DeleteSession(session.ID); err != nil {
		t.Fatal(err)
	}
	if r := s.restorePosition(); r.Agent != b.ID || r.Session != "" {
		t.Fatal("stale position", r)
	}
}

func TestDeleteAgentIsolation(t *testing.T) {
	s := fixture(t, nil)
	a := run(t, s, request{Action: "create", Text: "one"}).(data)["Agent"].(string)
	b := run(t, s, request{Action: "create", Text: "two"}).(data)["Agent"].(string)
	run(t, s, request{Action: "view", Agent: a, Remember: true})
	for _, folder := range []string{"loom", "attachments"} {
		for _, id := range []string{a, b} {
			if err := os.MkdirAll(filepath.Join(s.dir, folder, id, "session"), 0700); err != nil {
				t.Fatal(err)
			}
		}
	}
	r := request{Action: "deleteAgent", Agent: a, Text: "one", Approved: true}
	for _, bad := range []request{{Action: r.Action, Agent: a, Text: "one"}, {Action: r.Action, Agent: b, Text: "one", Approved: true}, {Action: r.Action, Agent: "one", Text: "one", Approved: true}} {
		if _, err := s.handle(t.Context(), bad); err == nil {
			t.Fatal("accepted", bad)
		}
	}
	s.agents = map[string]*agentSlot{a: {active: &operation{}}}
	if _, err := s.handle(t.Context(), r); err == nil {
		t.Fatal("deleted busy agent")
	}
	s.agents[a].active = nil
	concurrent, err := s.store.Load(s.dir, b)
	if err != nil {
		t.Fatal(err)
	}
	run(t, s, r)
	s.retired.Wait()
	if err := concurrent.Rename(concurrent.Lookup(b), "kept"); err != nil {
		t.Fatal(err)
	}
	for _, folder := range []string{"loom", "attachments"} {
		if _, err := os.Stat(filepath.Join(s.dir, folder, a)); !os.IsNotExist(err) {
			t.Fatal("retained", folder)
		}
		if _, err := os.Stat(filepath.Join(s.dir, folder, b)); err != nil {
			t.Fatal(err)
		}
	}
	state, err := q3.Load(s.dir)
	if err != nil || state.Lookup(a) != nil || state.Lookup("kept") == nil || len(state.PendingAgentDeletes) > 0 || s.restorePosition().Agent != b {
		t.Fatal("deletion did not persist", err)
	}
	s.publish(state)
	run(t, s, request{Action: r.Action, Agent: b, Text: "kept", Approved: true})
	s.retired.Wait()
	if v := run(t, s, request{Action: "restore"}).(view); v.Agent != "" || len(v.Agents) > 0 {
		t.Fatal("last agent")
	}
}
