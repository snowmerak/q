package q3

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	llm "github.com/snowmerak/q/v3/pkg/llm"
	"github.com/snowmerak/q/v3/pkg/llm/decisions"
)

func skillLoop(t *testing.T) *Loop {
	t.Helper()
	l := testLoop(t)
	for i := range 42 {
		id := fmt.Sprint("s", i)
		l.Agent.Docs[id] = Document{ID: id, Source: id + "/SKILL.md", Scope: "general", Kind: "skill", Text: "---\nname: " + id + "\ndescription: help\n---\nprivate body"}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		if strings.Contains(string(data), "offline") {
			http.Error(w, "offline", http.StatusServiceUnavailable)
			return
		}
		offset := 0
		if strings.Contains(string(data), "feedback") {
			offset = 16
		}
		var hits []object
		for i := offset; i < 42; i++ {
			hits = append(hits, object{"_id": fmt.Sprint("s", i)})
		}
		_ = json.NewEncoder(w).Encode(object{"hits": object{"hits": hits}})
	}))
	t.Cleanup(srv.Close)
	l.Library = &Library{warning: io.Discard, search: &Search{client: srv.Client(), name: "test", cfg: SearchConfig{Driver: "opensearch", URL: srv.URL}}}
	return l
}

func TestSkillTriggers(t *testing.T) {
	l := skillLoop(t)
	l.Approve = func(name, _ string) (bool, error) { return name == "get_skill", nil }
	l.Ask = func(string) (string, error) { return "feedback", nil }
	l.Client = &script{calls("task_start", `{"objective":"check"}`), calls("ask_to_user", `{"question":"which?"}`), calls("get_skill", `{"id":"s0"}`), calls("task_complete", `{"summary":"done","reply":"마쳤어","outcome":"succeeded"}`)}
	if err := l.Turn(t.Context(), "go"); err != nil {
		t.Fatal(err)
	}
	s := l.Session
	if len(s.Hints) != 3 {
		t.Fatal(s.Hints)
	}
	for i, want := range []int{4, 6, 4} {
		h := s.Hints[i]
		if len(h.IDs) != want || h.At != i*2 || h.Trigger != []string{"user_input", "task_start", "ask_to_user"}[i] || h.IDs[0] != []string{"s0", "s4", "s16"}[i] {
			t.Fatal(h)
		}
	}
	msgs := l.messages()
	if !strings.Contains(msgs[1].Content, "help") || !strings.Contains(msgs[1].Content, "s0") || strings.Contains(msgs[1].Content, "private body") || !strings.Contains(msgs[7].Content, "private body") {
		t.Fatal("skill metadata/body separation")
	}
	for _, m := range s.History {
		if strings.Contains(m.Content, "q_skill_hints") {
			t.Fatal("modified original history")
		}
	}
	raw, _ := json.Marshal(l.Agent.Learning.Queue)
	if !strings.Contains(string(raw), "feedback") || strings.Contains(string(raw), "private body") || strings.Contains(string(raw), "q_skill_hints") {
		t.Fatal("learned tool output")
	}
	l.Client = &script{{Content: "ok"}}
	if err := l.Turn(t.Context(), "offline"); err != nil || len(s.Hints) != 3 {
		t.Fatal("search failure blocked chat", err)
	}
}

func TestSkillScopeAndRead(t *testing.T) {
	l := skillLoop(t)
	l.Session.Project = "repo"
	d := l.Agent.Docs["s0"]
	d.Scope = Scope("other")
	l.Agent.Docs[d.ID] = d
	d = l.Agent.Docs["s1"]
	d.Kind = "archive"
	l.Agent.Docs[d.ID] = d
	d = l.Agent.Docs["s2"]
	d.ID = "s3"
	d.Scope = Scope("repo")
	l.Agent.Docs[d.ID] = d
	d = l.Agent.Docs["s4"]
	d.Offset = 2000
	d.Source = "s5/SKILL.md"
	l.Agent.Docs[d.ID] = d
	l.Session.ReadSkills = []string{"s6"}
	l.record(llm.Message{Role: llm.RoleUser, Content: "work"})
	l.hintSkills(t.Context(), "user_input", "work")
	if len(l.Session.Hints) != 1 || !slices.Equal(l.Session.Hints[0].IDs, []string{"s3", "s5", "s7"}) {
		t.Fatal(l.Session.Hints)
	}
	delete(l.Agent.Docs, "s3")
	if strings.Contains(l.messages()[1].Content, "s3") {
		t.Fatal("displayed removed skill")
	}
}

func TestDecisionsSkillLimit(t *testing.T) {
	l := skillLoop(t)
	var evaluations atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == "GET" {
			_, _ = fmt.Fprint(w, `{"models":[{"name":"mock"}]}`)
			return
		}
		call := evaluations.Add(1)
		var data struct {
			Model     string
			Questions map[string]json.RawMessage
		}
		if err := json.NewDecoder(r.Body).Decode(&data); err != nil {
			t.Error(err)
		}
		if data.Model != "mock" {
			t.Error("unexpected skill model", data.Model)
		}
		if len(data.Questions) != 32 {
			t.Errorf("got %d candidates", len(data.Questions))
		}
		answers := object{}
		for id, q := range data.Questions {
			if strings.Contains(string(q), "private body") {
				t.Error("sent instructions to Decisions")
			}
			score := 3
			if id == "d31" {
				score = 4
			}
			if call == 4 && id != "d0" || call == 5 {
				score = 2
			}
			if call == 6 {
				continue
			}
			p := map[int]int{0: 0, 1: 0, 2: 0, 3: 0, 4: 0}
			p[score] = 1
			answers[id] = object{"type": "score", "confidence": 1, "score": score, "probabilities": p}
		}
		_ = json.NewEncoder(w).Encode(object{"model": "mock", "usage": object{"input_tokens": 1, "output_tokens": 0}, "answers": answers})
	}))
	defer srv.Close()
	j, err := decisions.NewRegistry(decisions.Config{Providers: []decisions.ProviderConfig{{ID: "local", Protocol: "jev", BaseURL: srv.URL}}, DefaultModelID: "local/global"}, os.Getenv)
	if err != nil {
		t.Fatal(err)
	}
	l.Library.judge = j
	l.Agent.Models.Decisions = "local/mock"
	l.record(llm.Message{Role: llm.RoleUser, Content: "work"})
	for trigger, want := range map[string]int{"user_input": 6, "ask_to_user": 6, "task_start": 8} {
		l.Session.Hints = nil
		l.hintSkills(t.Context(), trigger, "work")
		if len(l.Session.Hints) != 1 || len(l.Session.Hints[0].IDs) != want || l.Session.Hints[0].IDs[0] != "s31" {
			t.Fatal(trigger, l.Session.Hints)
		}
	}
	// A score at the floor qualifies. Partial matches and an invalid batch
	// must not fill unused recommendation slots.
	for _, want := range []int{1, 0, 0} {
		l.Session.Hints = nil
		l.hintSkills(t.Context(), "user_input", "work")
		if len(l.Session.Hints) != want || want == 1 && !slices.Equal(l.Session.Hints[0].IDs, []string{"s0"}) {
			t.Fatalf("floor or invalid score handling: %+v", l.Session.Hints)
		}
	}
	if evaluations.Load() != 6 {
		t.Fatal("expected one scoring request per trigger")
	}
}
