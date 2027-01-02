package q3

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/snowmerak/q/v3/pkg/app/config"
	llm "github.com/snowmerak/q/v3/pkg/llm"
	"github.com/snowmerak/q/v3/pkg/task"
)

func appendPair(h []llm.Message, name, args, output string) []llm.Message {
	m := calls(name, args)
	m.Role = llm.RoleAssistant
	return append(h, m, llm.Message{Role: llm.RoleTool, ToolCallID: "c", Content: output})
}

func repeatDue(h []llm.Message, nudges []int) bool {
	_, match := scanRepeat(h, nudges)
	return match.width > 0
}

func TestRepeatDue(t *testing.T) {
	for _, tc := range []struct {
		name  string
		want  bool
		steps func([]llm.Message, int) []llm.Message
	}{
		{"read and retry stale edit", true, func(h []llm.Message, i int) []llm.Message {
			h = appendPair(h, "read_file", []string{`{"path":"./a"}`, `{"path":"a","start_line":1}`, `{"path":"a"}`}[i], "1#AA:text")
			return appendPair(h, "edit_file", fmt.Sprintf(`{"path":"a","start_anchor":"%d#XX"}`, i), fmt.Sprintf("tool failed: stale start_anchor %d#XX (current 1#AA); re-read file", i))
		}},
		{"same arguments different order", true, func(h []llm.Message, i int) []llm.Message {
			return appendPair(h, "mcp_test", []string{`{"q":"a","n":1}`, `{"n":1, "q":"a"}`, `{ "q":"a","n":1 }`}[i], "same")
		}},
		{"loom preview", true, func(h []llm.Message, i int) []llm.Message {
			return appendPair(h, "read_file", `{"path":"a"}`, fmt.Sprintf("Output exceeded inline limit (19000 bytes) and was stored as Loom artifact loom://%032x.\nUse id=%032x\n\nPreview:\ntext", i, i))
		}},
		{"different files", false, func(h []llm.Message, i int) []llm.Message {
			return appendPair(h, "read_file", fmt.Sprintf(`{"path":"file%d"}`, i), "same")
		}},
		{"changing content", false, func(h []llm.Message, i int) []llm.Message {
			return appendPair(h, "read_file", `{"path":"a"}`, fmt.Sprint(i))
		}},
		{"paging", false, func(h []llm.Message, i int) []llm.Message {
			return appendPair(h, "loom_read", fmt.Sprintf(`{"id":"a","offset":%d}`, i), "same")
		}},
		{"waiting", false, func(h []llm.Message, i int) []llm.Message {
			return appendPair(h, "wait", `{"command_id":"x"}`, `{"done":false,"output":""}`)
		}},
		{"same command and exit result", true, func(h []llm.Message, i int) []llm.Message {
			h = appendPair(h, "run_command", `{"command":"go test"}`, fmt.Sprintf(`{"command_id":"job%d","status":"running"}`, i))
			return appendPair(h, "wait", fmt.Sprintf(`{"command_id":"job%d"}`, i), fmt.Sprintf(`{"command_id":"job%d","done":true,"output":"failed","exit_code":1}`, i))
		}},
		{"same inline command result", true, func(h []llm.Message, i int) []llm.Message {
			return appendPair(h, "run_command", fmt.Sprintf(`{"command":"go test"%s}`, []string{"", `,"async":false`, ""}[i]), fmt.Sprintf(`{"command_id":"job%d","done":true,"output":"failed","exit_code":1}`, i))
		}},
		{"changing inline output", false, func(h []llm.Message, i int) []llm.Message {
			return appendPair(h, "run_command", `{"command":"go test"}`, fmt.Sprintf(`{"command_id":"job%d","done":true,"output":"%d","exit_code":0}`, i, i))
		}},
		{"independent commands", false, func(h []llm.Message, i int) []llm.Message {
			return appendPair(h, "wait", fmt.Sprintf(`{"command_id":"job%d"}`, i), fmt.Sprintf(`{"command_id":"job%d","done":true,"exit_code":0}`, i))
		}},
		{"polling", false, func(h []llm.Message, i int) []llm.Message {
			return appendPair(h, "cmd_status", `{"command_id":"x"}`, `{"done":false}`)
		}},
		{"new turn", false, func(h []llm.Message, i int) []llm.Message {
			return appendPair(append(h, llm.Message{Role: llm.RoleUser, Content: "check again"}), "list_directory", "{}", "ok")
		}},
		{"user clarification", false, func(h []llm.Message, i int) []llm.Message {
			return appendPair(appendPair(h, "ask_to_user", "{}", "again"), "list_directory", "{}", "ok")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var h []llm.Message
			for i := range 3 {
				h = tc.steps(h, i)
				if repeatDue(h, nil) != (i == 2 && tc.want) {
					t.Fatalf("iteration %d", i+1)
				}
			}
		})
	}
}

func TestRepeatBatchAndCooldown(t *testing.T) {
	var h []llm.Message
	batch := calls("read_file", `{"path":"a"}`)
	batch.Role = llm.RoleAssistant
	b := calls("list_directory", "{}").ToolCalls[0]
	b.ID = "b"
	batch.ToolCalls = append(batch.ToolCalls, b)
	var nudges []int
	for i := 1; i <= 6; i++ {
		h = append(h, batch, llm.Message{Role: llm.RoleTool, ToolCallID: "b", Content: "listing"})
		if repeatDue(h, nudges) {
			t.Fatal("reminder inside a tool batch")
		}
		h = append(h, llm.Message{Role: llm.RoleTool, ToolCallID: "c", Content: "text"})
		if repeatDue(h, nudges) != (i%3 == 0) {
			t.Fatal("batch", i)
		}
		if i%3 == 0 {
			nudges = append(nudges, len(h)-1)
		}
	}
}

// A scripted model changes course only when the host nudges it.
type repeatingModel struct{ requests []llm.ChatRequest }

func (c *repeatingModel) Chat(_ context.Context, r llm.ChatRequest) (*llm.ChatResponse, error) {
	c.requests = append(c.requests, r)
	var m llm.Message
	switch {
	case len(c.requests) == 1:
		m = calls("task_start", `{"objective":"check the directory"}`)
	case strings.HasPrefix(r.Messages[len(r.Messages)-1].Content, repetitionNudge):
		m = calls("task_complete", `{"outcome":"succeeded","summary":"checked","reply":"done"}`)
	case len(c.requests) > 5:
		return nil, fmt.Errorf("did not change course")
	default:
		m = calls("run_command", `{"command":"echo here"}`)
		m.ToolCalls[0].ID = fmt.Sprint(len(c.requests))
	}
	return &llm.ChatResponse{Choices: []llm.Choice{{Message: m}}}, nil
}

func TestRepeatNudgeTurnAndReplay(t *testing.T) {
	l := testLoop(t)
	l.Session.Project = t.TempDir()
	l.Model = "mock/chat"
	manager := task.NewCommandManager(0)
	defer manager.Close()
	release, err := l.AttachTools(t.Context(), config.Default(), manager, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	approved := 0
	l.Approve = func(name, args string) (bool, error) { approved++; return true, nil }
	c := &repeatingModel{}
	l.Client = c
	if err := l.Turn(t.Context(), "check"); err != nil {
		t.Fatal(err)
	}
	s := l.Session
	if len(c.requests) != 5 || approved != 3 || s.Pending || s.LastOutcome != "succeeded" || len(s.Prompt.Nudges) != 1 {
		t.Fatalf("calls=%d approvals=%d nudges=%v", len(c.requests), approved, s.Prompt.Nudges)
	}
	for i := 1; i < len(c.requests); i++ {
		checkPrefix(t, c.requests[i-1], c.requests[i])
	}
	st, err := Load(l.Dir)
	if err != nil {
		t.Fatal(err)
	}
	l.State, l.Agent, l.Session = st, st.Agents[0], st.Agents[0].Sessions[0]
	l.record(llm.Message{Role: llm.RoleUser, Content: "continue"})
	r, err := l.request(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	checkPrefix(t, c.requests[4], r)
	if strings.Count(string(promptJSON(r.Messages)), "Q3 host reminder") != 1 || strings.Contains(string(promptJSON(l.Agent)), "Q3 host reminder") {
		t.Fatal("duplicate or persisted reminder text")
	}
}

func TestRepeatNudgeDuringCompaction(t *testing.T) {
	l := testLoop(t)
	l.Model = "mock/chat"
	l.ChatWindow = 8192
	s := l.Session
	s.Pending = true
	s.Objective = "inspect"
	s.History = []llm.Message{{Role: llm.RoleUser, Content: "inspect"}}
	for range 3 {
		s.History = appendPair(s.History, "read_file", `{"path":"a"}`, strings.Repeat("x", 32000))
	}
	l.Client = &script{{Content: "memo"}}
	for range 2 {
		r, err := l.request(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		m := r.Messages
		if s.Digest.Anchor == 0 || !completeGroups(m) || !strings.HasPrefix(m[len(m)-1].Content, repetitionNudge) || !strings.Contains(m[len(m)-1].Content, "100% similarity): read_file") || m[len(m)-2].Role != llm.RoleTool || len(s.Prompt.Nudges) != 1 {
			t.Fatal("lost or duplicated reminder during short replay")
		}
	}
	for range 3 {
		s.History = appendPair(s.History, "read_file", `{"path":"a"}`, strings.Repeat("x", 32000))
	}
	l.checkpointPrompt(t.Context())
	if len(s.Prompt.Repeats) != 2 || s.Prompt.Repeats[1].Returns != 1 {
		t.Fatal("lost prior strategy during compaction")
	}
}
