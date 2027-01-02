package q3

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	llm "github.com/snowmerak/q/v3/pkg/llm"
)

func TestArchiveContext(t *testing.T) {
	l := testLoop(t)
	l.Library = &Library{}
	approvals := 0
	l.Approve = func(string, string) (bool, error) { approvals++; return true, nil }
	l.Session.Project = "project"
	old := l.Session.ID
	for _, m := range []llm.Message{
		{Role: llm.RoleUser, Content: "outside"},
		{Role: llm.RoleAssistant, Content: "before"},
		{Role: llm.RoleTool, Content: "secret"},
		{Role: llm.RoleUser, Content: "needle"},
		{Role: llm.RoleAssistant, Content: "after"},
	} {
		l.record(m)
	}
	var id string
	for key, d := range l.Agent.Docs {
		if d.Text == "needle" {
			id = key
		}
	}
	if id == "" {
		t.Fatal("missing hit")
	}
	l.Session, _ = l.Agent.Session("", "other")
	l.Session.Objective = "review"
	invoke := func(before int) (string, error) {
		return l.invoke(t.Context(), calls("get_archive_context", fmt.Sprintf(`{"id":%q,"before":%d,"after":1}`, id, before)).ToolCalls[0], "", true)
	}
	if _, err := invoke(1); err == nil || approvals != 0 {
		t.Fatal("scope leak")
	}
	l.Session.Project = "project"
	if _, err := invoke(-1); err == nil || approvals != 0 {
		t.Fatal("bad range")
	}
	got, err := invoke(1)
	if err != nil || !strings.Contains(got, "needle") || !strings.Contains(got, "before") || !strings.Contains(got, "after") || strings.Contains(got, "outside") || strings.Contains(got, "secret") {
		t.Fatal(got, err)
	}
	l.Session.History = []llm.Message{calls("get_archive_context", fmt.Sprintf(`{"id":%q}`, id)), {Role: llm.RoleTool, Content: got}}
	l.Session.History[1].ToolCallID = l.Session.History[0].ToolCalls[0].ID
	if err = l.Agent.DeleteSession(old); err != nil {
		t.Fatal(err)
	}
	if _, err = invoke(1); err == nil || strings.Contains(l.Session.History[1].Content, "needle") {
		t.Fatal("retained deleted record")
	}
}

func TestDeleteWholeAgentIndex(t *testing.T) {
	for _, driver := range []string{"qdrant", "opensearch"} {
		t.Run(driver, func(t *testing.T) {
			id := testLoop(t).Agent.ID
			hits := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/test/_refresh" {
					return
				}
				body, _ := io.ReadAll(r.Body)
				if !strings.Contains(string(body), id) || !strings.Contains(string(body), "agent") || strings.Contains(string(body), "archive") {
					t.Error(string(body))
				}
				hits++
				if driver == "qdrant" {
					io.WriteString(w, `{"result":{"status":"completed"}}`)
				} else {
					io.WriteString(w, `{"deleted":2,"failures":[]}`)
				}
			}))
			defer srv.Close()
			s := &Search{name: "test", cfg: SearchConfig{URL: srv.URL, Driver: driver}, client: srv.Client()}
			lib := &Library{search: s}
			if stamp, err := lib.RemoveAgentIndex(t.Context(), id, []string{"other"}); stamp != "" || err != nil {
				t.Fatal(stamp, err)
			}
			if stamp, err := lib.RemoveAgentIndex(t.Context(), id, []string{s.stamp()}); stamp == "" || err != nil || hits != 1 {
				t.Fatal(stamp, err, hits)
			}
		})
	}
}
