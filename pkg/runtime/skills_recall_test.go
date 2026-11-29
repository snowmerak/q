package runtime_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/snowmerak/q/v2/pkg/app/config"
	"github.com/snowmerak/q/v2/pkg/domain"
	"github.com/snowmerak/q/v2/pkg/llm/decisions"
	"github.com/snowmerak/q/v2/pkg/llm/gateway"
	"github.com/snowmerak/q/v2/pkg/runtime"
	"github.com/snowmerak/q/v2/pkg/storage/rdb/sqlite"
	"github.com/snowmerak/q/v2/pkg/storage/search/blevehnsw"
	"github.com/snowmerak/q/v2/pkg/task"
)

func setupAutoSkillFixture(
	t *testing.T,
	needsSkillsProb float64,
	plannerQueries []string,
) (
	eng *runtime.Engine,
	rdb *sqlite.Store,
	room domain.Room,
	capturedPrompts *[]string,
	mu *sync.Mutex,
) {
	t.Helper()
	var (
		promptsMu sync.Mutex
		prompts   []string
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		switch r.URL.Path {
		case "/v1/models":
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"data":[{"id":"chat-1","context_length":32768}]}`)
		case "/v1/decisions":
			w.Header().Set("Content-Type", "application/json")
			raw := string(body)
			switch {
			case strings.Contains(raw, `"needs_skills"`):
				_ = json.NewEncoder(w).Encode(map[string]any{
					"model": "dec-1",
					"usage": map[string]any{"input_tokens": 5, "output_tokens": 1},
					"answers": []map[string]any{
						{"name": "needs_skills", "type": "predicate", "probability": needsSkillsProb},
					},
				})
			case strings.Contains(raw, `"Is this Agent Skill directly applicable`):
				var decReq struct {
					Input     string `json:"input"`
					Questions []struct {
						Name string `json:"name"`
					} `json:"questions"`
				}
				var state struct {
					Candidates []struct {
						Key  string `json:"key"`
						Name string `json:"name"`
					} `json:"candidates"`
				}
				_ = json.Unmarshal(body, &decReq)
				_ = json.Unmarshal([]byte(decReq.Input), &state)
				ans := make([]map[string]any, 0, len(decReq.Questions))
				for _, cand := range state.Candidates {
					prob := 0.10
					if cand.Name == "go-tooling" {
						prob = 0.92
					}
					ans = append(ans, map[string]any{"name": cand.Key, "type": "predicate", "probability": prob})
				}
				_ = json.NewEncoder(w).Encode(map[string]any{
					"model":   "dec-1",
					"usage":   map[string]any{"input_tokens": 5, "output_tokens": 1},
					"answers": ans,
				})
			default:
				var decReq struct {
					Questions []struct {
						Name string `json:"name"`
						Type string `json:"type"`
					} `json:"questions"`
				}
				_ = json.Unmarshal(body, &decReq)
				ans := make([]map[string]any, 0, len(decReq.Questions))
				for _, q := range decReq.Questions {
					if q.Type == "score" {
						ans = append(ans, map[string]any{"name": q.Name, "type": "score", "score": 0.0, "confidence": 0.9})
					} else {
						ans = append(ans, map[string]any{"name": q.Name, "type": "predicate", "probability": 0.1})
					}
				}
				_ = json.NewEncoder(w).Encode(map[string]any{
					"model":   "dec-1",
					"usage":   map[string]any{"input_tokens": 5, "output_tokens": 1},
					"answers": ans,
				})
			}
		case "/v1/chat/completions":
			var req struct {
				Stream   bool              `json:"stream"`
				Messages []json.RawMessage `json:"messages"`
			}
			_ = json.Unmarshal(body, &req)
			raw := string(body)
			if !req.Stream {
				w.Header().Set("Content-Type", "application/json")
				if strings.Contains(raw, "Translate non-English requests into 1 to 3 concise English keyword queries") {
					payload, _ := json.Marshal(map[string]any{"queries": plannerQueries})
					_ = json.NewEncoder(w).Encode(map[string]any{
						"choices": []map[string]any{
							{"index": 0, "message": map[string]any{"role": "assistant", "content": string(payload)}},
						},
					})
					return
				}
				_, _ = io.WriteString(w, `{"choices":[{"index":0,"message":{"role":"assistant","content":"[]"}}]}`)
				return
			}
			promptsMu.Lock()
			prompts = append(prompts, raw)
			promptsMu.Unlock()

			w.Header().Set("Content-Type", "text/event-stream")
			fl, _ := w.(http.Flusher)
			_, _ = w.Write([]byte("data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"OK\"}}]}\n\n"))
			_, _ = w.Write([]byte("data: [DONE]\n\n"))
			if fl != nil {
				fl.Flush()
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)

	dir := t.TempDir()
	store, err := sqlite.Open(t.Context(), filepath.Join(dir, "q.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	idx, err := blevehnsw.Open(filepath.Join(dir, "index"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = idx.Close() })

	skillsDir := filepath.Join(dir, "skills")
	writeSkill := func(name, desc, body string) {
		sd := filepath.Join(skillsDir, name)
		if err := os.MkdirAll(sd, 0o755); err != nil {
			t.Fatal(err)
		}
		content := "---\nname: " + name + "\ndescription: " + desc + "\n---\n" + body + "\n"
		if err := os.WriteFile(filepath.Join(sd, "SKILL.md"), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeSkill("go-tooling", "Guide Go tests, builds, race detection, and debugging.", "# Go Tooling\nRun go test ./...")
	writeSkill("romance-writing", "Shape romance arcs and relationship beats.", "# Romance\nBuild emotional stakes.")

	skillStore := task.NewIndexedSkillStore(idx, nil, skillsDir)
	if err := skillStore.SyncGlobal(t.Context()); err != nil {
		t.Fatal(err)
	}

	cfg := config.Default()
	cfg.LLM.Providers = []gateway.ProviderConfig{{
		ID:      "mock",
		Type:    "openai-compatible",
		Enabled: true,
		BaseURL: srv.URL + "/v1",
	}}
	cfg.LLM.Roles.ChatModel = "mock/chat-1"
	cfg.LLM.Roles.MemoryModel = ""
	cfg.LLM.Roles.RecallPlannerModel = "mock/chat-1"
	cfg.Decisions = decisions.Config{
		Providers:      []decisions.ProviderConfig{{ID: "d", Protocol: "openai", BaseURL: srv.URL + "/v1"}},
		Models:         []decisions.ModelConfig{{ID: "d/dec-1", ProviderID: "d", Model: "dec-1"}},
		DefaultModelID: "d/dec-1",
	}

	gw, err := gateway.NewContext(t.Context(), cfg.GatewayConfig())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = gw.Close() })
	decReg, err := decisions.NewRegistry(cfg.Decisions, nil)
	if err != nil {
		t.Fatal(err)
	}

	ctx := t.Context()
	persona, _ := store.Personas().Create(ctx, domain.Persona{Name: "Merak"})
	char, _ := store.Characters().Create(ctx, domain.Character{Name: "Dohyun", Personality: "Engineer"})
	rm, err := store.Rooms().Create(ctx, domain.Room{
		Title:           "DevRoom",
		Mode:            domain.RoomModeDirect,
		PersonaID:       persona.ID,
		PersonaSnapshot: persona,
	}, []domain.RoomMember{
		{CharacterID: char.ID, CharacterSnapshot: char, Active: true},
	})
	if err != nil {
		t.Fatal(err)
	}

	engine := runtime.NewEngine(store, idx, staticProviders{snap: runtime.ProviderSnapshot{
		Config:    cfg,
		Gateway:   gw,
		Decisions: decReg,
	}}, nil)
	reg := task.NewRegistry(task.RegistryDeps{Skills: skillStore})
	engine.SetTools(reg, dir)
	t.Cleanup(engine.Close)

	return engine, store, rm, &prompts, &promptsMu
}

func TestAutoSkillRecallDecisionsGateOffSkipsSearch(t *testing.T) {
	eng, _, room, prompts, mu := setupAutoSkillFixture(t, 0.05, []string{"go testing build"})
	ch, cancel := eng.Events().Subscribe(room.ID, 0)
	defer cancel()

	if _, err := eng.SubmitTurn(t.Context(), room.ID, runtime.SubmitTurnRequest{
		RequestID: "req-skill-gate-off",
		Text:      "오늘 점심 뭐 먹었어?",
	}); err != nil {
		t.Fatal(err)
	}
	waitForEvent(t, ch, "turn.completed", 5*time.Second)

	mu.Lock()
	defer mu.Unlock()
	if len(*prompts) != 1 {
		t.Fatalf("expected 1 actor prompt, got %d", len(*prompts))
	}
	if strings.Contains((*prompts)[0], "Relevant Agent Skills") || strings.Contains((*prompts)[0], "go-tooling") {
		t.Fatalf("expected no skill hints when needs_skills gate is off, got:\n%s", (*prompts)[0])
	}
}

func TestAutoSkillRecallDecisionsGateOnPlansQueriesAndInjectsHints(t *testing.T) {
	eng, _, room, prompts, mu := setupAutoSkillFixture(t, 0.95, []string{"go testing build"})
	ch, cancel := eng.Events().Subscribe(room.ID, 0)
	defer cancel()

	if _, err := eng.SubmitTurn(t.Context(), room.ID, runtime.SubmitTurnRequest{
		RequestID: "req-skill-gate-on",
		Text:      "Go 테스트랑 빌드 문제 좀 봐줘",
	}); err != nil {
		t.Fatal(err)
	}
	waitForEvent(t, ch, "turn.completed", 5*time.Second)

	mu.Lock()
	defer mu.Unlock()
	if len(*prompts) != 1 {
		t.Fatalf("expected 1 actor prompt, got %d", len(*prompts))
	}
	prompt := (*prompts)[0]
	if !strings.Contains(prompt, "Relevant Agent Skills") || !strings.Contains(prompt, "[Skill: go-tooling]") {
		t.Fatalf("expected go-tooling skill hint in prompt, got:\n%s", prompt)
	}
	if strings.Contains(prompt, "[Skill: romance-writing]") {
		t.Fatalf("expected unrelated skill romance-writing to be filtered out, got:\n%s", prompt)
	}
}

func TestAutoSkillRecallExplicitDollarMentionBypassesGate(t *testing.T) {
	eng, _, room, prompts, mu := setupAutoSkillFixture(t, 0.05, nil)
	ch, cancel := eng.Events().Subscribe(room.ID, 0)
	defer cancel()

	if _, err := eng.SubmitTurn(t.Context(), room.ID, runtime.SubmitTurnRequest{
		RequestID: "req-skill-explicit",
		Text:      "$go-tooling 기준으로 확인해줘",
	}); err != nil {
		t.Fatal(err)
	}
	waitForEvent(t, ch, "turn.completed", 5*time.Second)

	mu.Lock()
	defer mu.Unlock()
	if len(*prompts) != 1 {
		t.Fatalf("expected 1 actor prompt, got %d", len(*prompts))
	}
	if !strings.Contains((*prompts)[0], "[Skill: go-tooling]") {
		t.Fatalf("expected explicit $go-tooling mention to bypass gate and inject skill hint, got:\n%s", (*prompts)[0])
	}
}
