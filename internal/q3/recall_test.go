package q3

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/snowmerak/q/v3/pkg/llm/decisions"
)

func TestPastUserRecall(t *testing.T) {
	l := skillLoop(t)
	l.Session.Project = "repo"
	l.Agent.Docs = map[string]Document{}
	for i, source := range []string{"prev/1/user", "prev/1/user", "prev/2/assistant", l.Session.ID + "/1/user", "elsewhere/1/user", "prev/3/user", "prev/4/user"} {
		id := fmt.Sprint("s", i)
		scope := "general"
		if i == 4 {
			scope = Scope("another")
		}
		if i == 6 {
			scope = Scope("repo")
		}
		l.Agent.Docs[id] = Document{ID: id, Scope: scope, Kind: "archive", Source: source, Text: "excerpt-" + id}
	}
	var count atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodGet {
			_, _ = fmt.Fprint(w, `{"models":[{"name":"mock"}]}`)
			return
		}
		count.Add(1)
		var data struct {
			Model     string
			Questions map[string]json.RawMessage
		}
		if err := json.NewDecoder(r.Body).Decode(&data); err != nil {
			t.Error(err)
		}
		if data.Model != "mock" {
			t.Error("unexpected recall model", data.Model)
		}
		if len(data.Questions) != 3 {
			t.Error(data.Questions)
		}
		answers := object{}
		for i, score := range []int{3, 2, 4} {
			key := fmt.Sprint("d", i)
			if !strings.Contains(string(data.Questions[key]), "excerpt-"+[]string{"s0", "s5", "s6"}[i]) {
				t.Error("wrong candidate", key)
			}
			p := map[int]int{0: 0, 1: 0, 2: 0, 3: 0, 4: 0}
			p[score] = 1
			answers[key] = object{"type": "score", "confidence": 1, "score": score, "probabilities": p}
		}
		_ = json.NewEncoder(w).Encode(object{"model": "mock", "usage": object{"input_tokens": 1, "output_tokens": 0}, "answers": answers})
	}))
	defer srv.Close()
	j, err := decisions.NewRegistry(decisions.Config{Providers: []decisions.ProviderConfig{{ID: "local", Protocol: "jev", BaseURL: srv.URL}}}, os.Getenv)
	if err != nil {
		t.Fatal(err)
	}
	l.Library.judge = j
	l.Agent.Models.Decisions = "local/mock"
	l.Client = &script{{Content: "ok"}}
	if err := l.Turn(t.Context(), "기준이 뭐였지?"); err != nil {
		t.Fatal(err)
	}
	if count.Load() != 1 || !slices.Equal(l.Session.RecallIDs, []string{"s6", "s0"}) {
		t.Fatal(count.Load(), l.Session.RecallIDs)
	}
	if !strings.Contains(l.system().Content, "excerpt-s6") || strings.Contains(l.system().Content, "excerpt-s5") {
		t.Fatal("missing or weak recall")
	}
	raw, _ := json.Marshal([]any{l.Session.History, l.Agent.Learning.Queue})
	if strings.Contains(string(raw), "excerpt-") {
		t.Fatal("learned recall as evidence")
	}
	l.Session.Project = ""
	if strings.Contains(l.system().Content, "excerpt-s6") {
		t.Fatal("leaked project")
	}
	l.recall(t.Context(), "offline")
	if len(l.Session.RecallIDs) != 0 {
		t.Fatal("stale recall")
	}
}
