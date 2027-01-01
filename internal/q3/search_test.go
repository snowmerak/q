package q3

import (
	"context"
	"io"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	llm "github.com/snowmerak/q/v3/pkg/llm"
)

func TestSearchServers(t *testing.T) {
	for _, driver := range []string{"qdrant", "opensearch"} {
		for _, mode := range []string{"bm25", "hybrid"} {
			t.Run(driver+"/"+mode, func(t *testing.T) {
				url := os.Getenv("Q3_TEST_" + strings.ToUpper(driver))
				if url == "" {
					t.Skip("set disposable server URL")
				}
				ctx := t.Context()
				cfg := SearchConfig{Driver: driver, URL: url, GaruDir: os.Getenv("Q3_GARU_DIR"), Index: "test_" + uuid.NewString()}
				if mode == "hybrid" {
					cfg.Dimensions = 2
					cfg.Embed = func(_ context.Context, text string, q bool) ([]float32, error) {
						if text == "서울에서 자전거를 빌렸다" {
							return []float32{0, 1}, nil
						}
						return []float32{1, 0}, nil
					}
				}
				s, err := OpenIndex(ctx, cfg)
				if err != nil {
					t.Fatal(err)
				}
				defer s.Close()
				defer func() {
					path := "/" + s.name
					if driver == "qdrant" {
						path = "/collections" + path
					}
					if _, err := s.request(ctx, "DELETE", path, nil, nil); err != nil {
						t.Error(err)
					}
				}()
				var ids []string
				for i, word := range []string{"서울에서 자전거를 빌렸다", "도심 이동 수단", "자전거", "자전거", "자전거"} {
					d := Document{ID: uuid.NewString(), Kind: "knowledge", Text: word, Scope: "general"}
					owner := "alpha"
					switch i {
					case 2:
						owner = "other"
					case 3:
						d.Scope = "elsewhere"
					case 4:
						d.Kind = "skill"
					}
					ids = append(ids, d.ID)
					if err = s.Put(ctx, owner, d); err != nil {
						t.Fatal(err)
					}
				}
				l := testLoop(t)
				l.Library = &Library{search: s, warning: io.Discard}
				l.record(llm.Message{Role: llm.RoleUser, Content: "자전거"})
				l.Agent.Add("archive", "general", "retained/1/user", "자전거")
				l.Agent.Add("skill", "general", "bike/SKILL.md", "---\nname: bike\ndescription: 자전거\n---\nprivate body")
				if err = l.Library.Sync(ctx, l.Agent, false); err != nil {
					t.Fatal(err)
				}
				if driver == "opensearch" {
					if _, err = s.request(ctx, "POST", "/"+s.name+"/_refresh", nil, nil); err != nil {
						t.Fatal(err)
					}
				}
				before, err := s.Find(ctx, l.Agent.ID, "general", "archive", "자전거", 8)
				if err != nil || len(before) != 2 {
					t.Fatal("archive fixture", before, err)
				}
				if err := l.Agent.DeleteSession(l.Session.ID); err != nil {
					t.Fatal(err)
				}
				if err := l.Library.SyncTurn(ctx, l.Agent); err != nil {
					t.Fatal(err)
				}
				after, err := s.Find(ctx, l.Agent.ID, "general", "archive", "자전거", 8)
				if err != nil || len(after) != 1 || l.Agent.Docs[after[0]].Source != "retained/1/user" {
					t.Fatal("unexpected archive after delete", after, err)
				}
				l.Session, err = l.Agent.Session("", "")
				if err != nil {
					t.Fatal(err)
				}
				query := "자전거를"
				if driver == "qdrant" {
					query = "자전거"
				}
				for until := time.Now().Add(4 * time.Second); ; {
					hits, err := s.Find(ctx, "alpha", "project", "knowledge", query, 8)
					if err != nil {
						t.Fatal(err)
					}
					want := ids[:1]
					if mode == "hybrid" {
						want = ids[:2]
					}
					if len(l.Session.Hints) == 0 {
						l.record(llm.Message{Role: llm.RoleUser, Content: "자전거"})
						l.hintSkills(ctx, "user_input", "자전거")
					}
					if slices.Equal(hits, want) && len(l.Session.Hints) == 1 && strings.Contains(l.messages()[len(l.Session.History)].Content, "bike") {
						break
					}
					if time.Now().After(until) {
						t.Fatalf("got %v, fixture ids %v", hits, ids)
					}
					time.Sleep(100 * time.Millisecond)
				}
			})
		}
	}
}

func TestFuse(t *testing.T) {
	if got := fuse([][]string{{"a", "b"}, {"c", "b"}}, 2); !slices.Equal(got, []string{"b", "a"}) {
		t.Fatal(got)
	}
}
