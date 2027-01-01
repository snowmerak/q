package q3ui

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/snowmerak/q/v3/internal/q3"
	llm "github.com/snowmerak/q/v3/pkg/llm"
)

// Send each agent to a real prompt boundary without sharing a scripted queue.
type askingClient struct{}

func (askingClient) Chat(_ context.Context, req llm.ChatRequest) (*llm.ChatResponse, error) {
	last := req.Messages[len(req.Messages)-1]
	m := llm.Message{Content: "확인했어요. " + last.Content}
	if last.Role != llm.RoleTool {
		args, _ := json.Marshal(map[string]string{"question": last.Content + " 진행할까요?"})
		m = call("ask_to_user", string(args))
	}
	return &llm.ChatResponse{Choices: []llm.Choice{{Message: m}}}, nil
}

type pausedClient struct {
	entered chan string
	release chan struct{}
}

func (c pausedClient) Chat(ctx context.Context, req llm.ChatRequest) (*llm.ChatResponse, error) {
	text := req.Messages[len(req.Messages)-1].Content
	c.entered <- text
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-c.release:
		return &llm.ChatResponse{Choices: []llm.Choice{{Message: llm.Message{Content: "finished " + text}}}}, nil
	}
}

func TestStopDuringOverlappingModelCalls(t *testing.T) {
	s := fixture(t, nil)
	client := pausedClient{make(chan string, 2), make(chan struct{})}
	s.client = client
	a := run(t, s, request{Action: "create", Text: "A"}).(data)["Agent"].(string)
	b := run(t, s, request{Action: "create", Text: "B"}).(data)["Agent"].(string)
	first := run(t, s, request{Action: "send", Agent: a, Text: "one"}).(status)
	second := run(t, s, request{Action: "send", Agent: b, Text: "two"}).(status)
	for range 2 {
		select {
		case <-client.entered:
		case <-s.ctx.Done():
			t.Fatal("model requests did not overlap")
		}
	}
	run(t, s, request{Action: "stop", Agent: a, ID: first.ID})
	waitAgent(t, s, a, false)
	if got := run(t, s, request{Action: "status", Agent: b}).(status); !got.Busy || got.ID != second.ID {
		t.Fatal("stop affected another agent", got)
	}
	close(client.release)
	waitAgent(t, s, b, false)
	v := run(t, s, request{Action: "view", Agent: b, Session: second.Session}).(view)
	if v.Pending || len(v.Messages) != 2 || !strings.Contains(v.Messages[1].Text, "two") {
		t.Fatal("second agent did not finish independently", v.Messages)
	}
}

func waitAgent(t *testing.T, s *Server, id string, waiting bool) status {
	t.Helper()
	for {
		got := run(t, s, request{Action: "status", Agent: id}).(status)
		if got.Error != "" || s.ctx.Err() != nil || got.Agent != id {
			t.Fatalf("unexpected agent status: %+v", got)
		}
		if waiting && got.Prompt != nil || !waiting && !got.Busy {
			return got
		}
		time.Sleep(time.Millisecond)
	}
}

func TestConcurrentAgents(t *testing.T) {
	for _, mode := range []string{"reverse", "stop", "together"} {
		t.Run(mode, func(t *testing.T) {
			s := fixture(t, nil)
			s.client = askingClient{}
			create := func(name string) string {
				return run(t, s, request{Action: "create", Text: name}).(data)["Agent"].(string)
			}
			a, b := create("소설가"), create("개발자")
			project := t.TempDir()
			wantProject, err := q3.Project(project)
			if err != nil {
				t.Fatal(err)
			}
			run(t, s, request{Action: "send", Agent: a, Text: "소설", Project: project})
			one := waitAgent(t, s, a, true)
			run(t, s, request{Action: "send", Agent: b, Text: "코드"})
			two := waitAgent(t, s, b, true)
			c := create("세 번째")
			if !strings.Contains(one.Prompt.Question, "소설") || !strings.Contains(two.Prompt.Question, "코드") {
				t.Fatal(one.Prompt, two.Prompt)
			}
			active := run(t, s, request{Action: "activity"}).(map[string]activity)
			if len(active) != 2 || !active[a].Waiting || !active[b].Waiting {
				t.Fatal(active)
			}
			for _, bad := range []request{
				{Action: "send", Agent: a, Text: "duplicate"},
				{Action: "answer", Agent: a, ID: two.Prompt.ID, Text: "wrong"},
				{Action: "stop", Agent: b, ID: one.ID},
				{Action: "agentName", Agent: b, Text: "wrong"},
				{Action: "configure"},
			} {
				if _, err := s.handle(t.Context(), bad); err == nil {
					t.Fatal("accepted", bad)
				}
			}
			run(t, s, request{Action: "answer", Agent: b, ID: two.Prompt.ID, Text: "B-only"})
			if mode != "together" {
				waitAgent(t, s, b, false)
				v := run(t, s, request{Action: "view", Agent: a}).(view)
				if v.Project != wantProject {
					t.Fatalf("live project = %q, want %q", v.Project, wantProject)
				}
				if v.Status.Prompt == nil || v.Status.Prompt.ID != one.Prompt.ID || len(v.Messages) != 0 || len(v.Sessions) != 0 {
					t.Fatal("lost or duplicated live session", v.Status, v.Messages)
				}
			}
			if mode == "stop" {
				run(t, s, request{Action: "stop", Agent: a, ID: one.ID})
			} else {
				run(t, s, request{Action: "answer", Agent: a, ID: one.Prompt.ID, Text: "A-only"})
			}
			waitAgent(t, s, a, false)
			waitAgent(t, s, b, false)
			fresh, err := q3.Load(s.dir)
			if err != nil {
				t.Fatal(err)
			}
			if len(fresh.Agents) != 3 || fresh.Lookup(c) == nil {
				t.Fatal("lost agent created during work")
			}
			for _, st := range []status{one, two} {
				agent := fresh.Lookup(st.Agent)
				if len(agent.Sessions) != 1 || agent.Sessions[0].ID != st.Session {
					t.Fatal("lost session", st)
				}
				paused := st.Agent == a && mode == "stop"
				if agent.Sessions[0].Pending != paused {
					t.Fatal("incorrect interruption state")
				}
				raw, _ := json.Marshal(agent)
				if strings.Contains(string(raw), "A-only") != (st.Agent == a && !paused) || strings.Contains(string(raw), "B-only") != (st.Agent == b) {
					t.Fatal("wrong answer saved", st.Agent)
				}
			}
		})
	}
}
