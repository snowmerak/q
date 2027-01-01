package q3

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/snowmerak/q/v3/pkg/domain"
	llm "github.com/snowmerak/q/v3/pkg/llm"
	"github.com/snowmerak/q/v3/pkg/memory"
)

func TestDeleteAfterReview(t *testing.T) {
	l := testLoop(t)
	for i, quote := range []string{"첫 작업 결과부터", "두 번째도 결과부터"} {
		replies := script{recordChoice(t, l, quote)}
		if i == 1 {
			replies = append(replies, llm.Message{Content: `[{"id":null,"text":"검증 후 판단","evidence":[0,1]}]`})
		}
		l.Client = &replies
		if err := l.Reflect(t.Context(), "idle"); err != nil {
			t.Fatal(err)
		}
	}
	if err := l.Agent.DeleteSession(l.Session.ID); err != nil {
		t.Fatal(err)
	}
	l.Session, _ = l.Agent.Session("", "")
	prompt := l.system().Content
	if !strings.Contains(prompt, "검증 결과 먼저") || !strings.Contains(prompt, "검증 후 판단") || strings.Contains(prompt, "작업 결과부터") || strings.Contains(prompt, "두 번째도") {
		t.Fatal(prompt)
	}
}

func TestDeleteSessionPreservesLearning(t *testing.T) {
	l := testLoop(t)
	a, s := l.Agent, l.Session
	s.Project = "moved-project"
	scope := Scope(s.Project)
	const secret = "delete-this-evidence"
	s.TurnID = "last"
	s.TurnIDs = []string{"first", "last"}
	s.Digest.Text = secret
	l.record(llm.Message{Role: llm.RoleUser, Content: secret})
	l.record(llm.Message{Role: llm.RoleAssistant, Content: secret})
	var removed string
	for id, d := range a.Docs {
		if strings.HasSuffix(d.Source, "/user") {
			removed = id
		}
	}
	a.Facts = []Fact{
		{Key: "name", Value: "루나", Source: secret, TurnID: "first", Active: true, Explicit: true, Scope: "general"},
		{Key: "preference", Value: secret, Source: secret, TurnID: "legacy", Scope: scope},
	}
	keep, err := a.Session("", "")
	if err != nil {
		t.Fatal(err)
	}
	keep.TurnID = "other"
	a.Add("archive", "general", keep.ID+"/1/user", "untouched")
	a.Add("knowledge", scope, "notes", "knowledge")
	a.Add("skill", scope, "guide", "skill")
	keep.RecallIDs = []string{removed}
	keep.History = []llm.Message{
		calls("get_archive_record", `{"id":"`+removed+`"}`), {Role: llm.RoleTool, ToolCallID: "c", Content: secret},
		calls("search_archive", "{}"), {Role: llm.RoleTool, ToolCallID: "c", Content: `[{"id":"` + removed + `","excerpt":"` + secret + `"},{"id":"other","excerpt":"keep"}]`},
	}
	value := "먼저 검토"
	a.Learning.Books = map[string]*Book{scope: {
		Values:       []domain.CharacterValue{{ID: "v", Text: value}},
		Observations: []Claim{{Turn: "first", Kind: "persona", Source: "user", Quote: secret}, {Turn: "other", Kind: "persona", Source: "user", Quote: "keep"}},
		Changes:      []Change{{Job: s.ID + "/last", Edits: []Decision{{ValueEdit: memory.ValueEdit{Text: &value}, Kind: "persona", Evidence: []int{0, 1}}}}},
	}}
	a.Learning.History = []Receipt{{ID: s.ID + "/last", Session: s.ID}, {Session: keep.ID}}
	a.Learning.Queue = []Review{{Receipt: Receipt{Session: s.ID}, Feedback: secret}, {Receipt: Receipt{Session: keep.ID}}}
	if err := a.DeleteSession(s.ID); err != nil {
		t.Fatal(err)
	}
	if err := l.State.Save(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(l.Dir, "agents.json"))
	if err != nil || strings.Contains(string(data), secret) || strings.Contains(string(data), s.ID) {
		t.Fatal("session data remained", err)
	}
	st, err := Load(l.Dir)
	if err != nil {
		t.Fatal(err)
	}
	a = st.Agents[0]
	traits := a.Character(scope)
	if len(traits) != 1 || traits[0].Kind != "persona" || traits[0].Text != value || len(traits[0].Evidence) != 1 || traits[0].Evidence[0] != "keep" || a.Profile(scope)["name"] != "루나" {
		t.Fatal(traits, a.Profile(scope))
	}
	if len(a.Sessions) != 1 || a.Sessions[0].ID != keep.ID || len(a.Sessions[0].RecallIDs) != 0 || !strings.Contains(a.Sessions[0].History[3].Content, "keep") || len(a.Docs) != 3 || len(a.Learning.Queue) != 1 || len(a.Learning.History) != 1 {
		t.Fatal("lost or leaked unrelated state")
	}
}

func TestArchiveDeletionRetry(t *testing.T) {
	for _, driver := range []string{"qdrant", "opensearch"} {
		t.Run(driver, func(t *testing.T) {
			l := testLoop(t)
			a := l.Agent
			l.record(llm.Message{Role: llm.RoleUser, Content: "do not send this"})
			var id string
			attempts := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "POST" {
					t.Error(r.Method)
				}
				if driver == "opensearch" && r.URL.Path == "/test/_refresh" {
					return
				}
				body, _ := io.ReadAll(r.Body)
				for _, want := range []string{id, a.ID, "archive"} {
					if !strings.Contains(string(body), want) {
						t.Errorf("missing selector %s", want)
					}
				}
				if strings.Contains(string(body), "do not send this") {
					t.Error("sent deleted content")
				}
				attempts++
				if driver == "qdrant" {
					if r.URL.RequestURI() != "/collections/test/points/delete?wait=true" {
						t.Error(r.URL)
					}
					if attempts == 1 {
						w.WriteHeader(503)
						return
					}
					io.WriteString(w, `{"result":{"status":"completed"}}`)
				} else {
					if r.URL.RequestURI() != "/test/_delete_by_query?refresh=true" {
						t.Error(r.URL)
					}
					if attempts == 1 {
						io.WriteString(w, `{"deleted":0,"failures":[{}]}`)
						return
					}
					io.WriteString(w, `{"deleted":1,"failures":[]}`)
				}
			}))
			defer srv.Close()
			s := &Search{name: "test", cfg: SearchConfig{URL: srv.URL, Driver: driver}, client: srv.Client()}
			lib := &Library{search: s}
			for k, d := range a.Docs {
				id = k
				d.Indexed = s.stamp()
				a.Docs[k] = d
			}
			if err := a.DeleteSession(l.Session.ID); err != nil {
				t.Fatal(err)
			}
			if err := lib.FlushArchiveDeletes(t.Context(), a); err == nil {
				t.Fatal("failed deletion acknowledged")
			}
			raw, _ := json.Marshal(a)
			var restored Agent
			if err := json.Unmarshal(raw, &restored); err != nil {
				t.Fatal(err)
			}
			s.name = "other"
			if err := lib.Sync(t.Context(), &restored, false); err != nil || len(restored.PendingArchiveDeletes) != 1 {
				t.Fatal("wrong index", err)
			}
			s.name = "test"
			if err := lib.SyncTurn(t.Context(), &restored); err != nil || len(restored.PendingArchiveDeletes) != 0 || attempts != 2 {
				t.Fatal("retry failed", err)
			}
		})
	}
}
