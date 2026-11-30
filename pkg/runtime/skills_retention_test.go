package runtime

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/snowmerak/q/v2/pkg/app/config"
	"github.com/snowmerak/q/v2/pkg/domain"
	llmprovider "github.com/snowmerak/q/v2/pkg/llm"
	"github.com/snowmerak/q/v2/pkg/llm/gateway"
	"github.com/snowmerak/q/v2/pkg/memory"
	"github.com/snowmerak/q/v2/pkg/storage/blob/localfs"
	"github.com/snowmerak/q/v2/pkg/storage/rdb/sqlite"
	"github.com/snowmerak/q/v2/pkg/task"
)

func TestRetainRecentSkillsBudgetAndNewestWhole(t *testing.T) {
	oldest := domain.RetainedSkill{Name: "oldest", Content: "oldest body"}
	oldRevision := domain.RetainedSkill{Name: "Guide", Path: ".", Content: strings.Repeat("outdated body ", 100)}
	reference := domain.RetainedSkill{Name: "guide", Path: `refs\example.md`, Content: "reference body"}
	newest := domain.RetainedSkill{Name: " GUIDE ", Path: "./SKILL.md", Content: "  newest body\r\n\n"}
	skills := []domain.RetainedSkill{oldest, oldRevision, reference, newest}
	window := 10 * (memory.EstimateTokens(reference.Content) + memory.EstimateTokens(newest.Content) + 32)
	if got := retainRecentSkills(skills, window); !slices.Equal(got, []domain.RetainedSkill{reference, newest}) {
		t.Fatalf("retained skills = %+v, want the two newest distinct skills in chronological order", got)
	}
	if got := retainRecentSkills(skills, window-1); !slices.Equal(got, []domain.RetainedSkill{newest}) {
		t.Fatalf("retained skills below the cutoff = %+v, want only the newest skill", got)
	}
	if got := retainRecentSkills(skills, 10); !slices.Equal(got, []domain.RetainedSkill{newest}) {
		t.Fatalf("oversized newest skill = %+v, want the whole skill verbatim", got)
	}
	if got := retainRecentSkills(skills, 0); got != nil {
		t.Fatalf("retained skills without a context window = %+v, want nil", got)
	}

	newReference := domain.RetainedSkill{Name: "guide", Path: "refs/../refs/example.md", Content: "updated reference"}
	added := []domain.RetainedSkill{newest, {Name: " ", Content: "ignored"}, newReference, {Name: "guide"}}
	if got := mergeRetainedSkills(skills[:3], added); !slices.Equal(got, []domain.RetainedSkill{oldest, newest, newReference}) {
		t.Fatalf("merged skills = %+v, want the latest valid occurrence of each name and path", got)
	}
}

func TestSkillRetentionAcrossTurnsPreservesPrefixAndReuses(t *testing.T) {
	mock := &skillRetentionGateway{rounds: [][]string{
		{" GO-TOOLING ", "go-tooling"}, nil,
		{"go-tooling"}, nil,
		nil,
		{"go-tooling"}, nil,
		nil,
	}}
	eng, room, skillDir := newSkillRetentionFixture(t, mock, domain.RoomModeDirect)
	original := "---\r\nname: go-tooling\r\ndescription: Go instructions\r\n---\r\n\r\n" +
		strings.Repeat("  Keep the original formatting.\r\n", 600) + "\r\n"
	writeRetentionSkill(t, skillDir, "go-tooling", original)
	firstTurnID := submitSkillRetentionTurn(t, eng, room.ID, "first request")
	requests := mock.streamMessages(t, 2)
	prefix := requests[0][0].TextContent()
	if strings.Contains(prefix, "Active Agent Skills") {
		t.Fatal("the first system prompt already contains retained skills")
	}
	firstResults := skillToolResults(requests[1])
	if len(firstResults) != 2 || firstResults[0] != original {
		t.Fatal("first get_skill call must return the complete original skill")
	}
	assertSkillReuseNotice(t, firstResults[1], "go-tooling", original)
	firstTurn, err := eng.rdb.Turns().Get(t.Context(), firstTurnID)
	if err != nil {
		t.Fatal(err)
	}
	checkpoint := reloadCheckpoint(firstTurn.CheckpointJSON)
	if len(checkpoint.LoadedSkills) != 2 || checkpoint.LoadedSkills[1].Content != original {
		t.Fatal("the direct checkpoint must save the full body even for a reused skill")
	}
	member := skillRetentionMember(t, eng, room.ID)
	if skills := member.ActorState.RetainedSkills; len(skills) != 1 || skills[0].Name != "go-tooling" || skills[0].Content != original {
		t.Fatal("the direct turn must persist one complete skill under its canonical name")
	}

	secondTurnID := submitSkillRetentionTurn(t, eng, room.ID, "second request")
	requests = mock.streamMessages(t, 4)
	secondInjection := retainedSkillInjection(t, requests[2], original)
	secondResults := skillToolResults(requests[3])
	if len(secondResults) != 1 {
		t.Fatalf("second-turn tool results = %d, want 1", len(secondResults))
	}
	assertSkillReuseNotice(t, secondResults[0], "go-tooling", original)
	invocations, err := eng.rdb.Tools().ListInvocationsByTurn(t.Context(), secondTurnID)
	if err != nil {
		t.Fatal(err)
	}
	if len(invocations) != 1 || invocations[0].ResultSummary != secondResults[0] {
		t.Fatal("the second turn must record the reuse notice as the invocation result")
	}

	submitSkillRetentionTurn(t, eng, room.ID, "third request")
	requests = mock.streamMessages(t, 5)
	if got := retainedSkillInjection(t, requests[4], original); got != secondInjection {
		t.Fatal("the original skill injection changed on the third turn")
	}

	updated := "---\nname: go-tooling\ndescription: Revised Go instructions\n---\n\n  New instructions.\n\n"
	writeRetentionSkill(t, skillDir, "go-tooling", updated)
	submitSkillRetentionTurn(t, eng, room.ID, "fourth request")
	requests = mock.streamMessages(t, 7)
	if got := skillToolResults(requests[6]); !slices.Equal(got, []string{updated}) {
		t.Fatal("a changed skill must be returned in full on the fourth turn")
	}

	submitSkillRetentionTurn(t, eng, room.ID, "fifth request")
	requests = mock.streamMessages(t, 8)
	retainedSkillInjection(t, requests[7], updated)
	for i, messages := range requests {
		if messages[0].TextContent() != prefix {
			t.Fatalf("system prompt changed on chat request %d without compaction", i+1)
		}
	}
}

func TestSkillRetentionSurvivesCompactionWithinBudget(t *testing.T) {
	mock := &skillRetentionGateway{rounds: [][]string{{"a", "b"}, nil, {"b", "a"}, nil}}
	eng, room, skillDir := newSkillRetentionFixture(t, mock, domain.RoomModeGroup)
	older := "---\nname: a\n---\n" + strings.Repeat("Older skill directions.\n", 8)
	newer := "---\r\nname: b\r\n---\r\n" + strings.Repeat("  Newer skill directions.\r\n", 8) + "\r\n"
	writeRetentionSkill(t, skillDir, "a", older)
	writeRetentionSkill(t, skillDir, "b", newer)
	turnID := submitSkillRetentionTurn(t, eng, room.ID, strings.Repeat("Conversation to summarize. ", 225))
	requests := mock.streamMessages(t, 2)
	if got := skillToolResults(requests[1]); !slices.Equal(got, []string{older, newer}) {
		t.Fatal("both skills must initially be loaded in full")
	}
	member := skillRetentionMember(t, eng, room.ID)
	if skills := member.ActorState.RetainedSkills; len(skills) != 2 || skills[0].Content != older || skills[1].Content != newer {
		t.Fatal("the group step must persist both skills in load order")
	}
	turn, err := eng.rdb.Turns().Get(t.Context(), turnID)
	if err != nil {
		t.Fatal(err)
	}
	if len(reloadCheckpoint(turn.CheckpointJSON).LoadedSkills) != 0 {
		t.Fatal("the group step must clear checkpointed skills after committing them")
	}

	messages, err := eng.rdb.Messages().List(t.Context(), room.ID, 0, 500)
	if err != nil {
		t.Fatal(err)
	}
	provider := eng.providers.Snapshot()
	defer provider.Close()
	models := ResolvedModels{ChatModel: "mock/chat-1", MemoryModel: "mock/chat-1", ContextWindow: 1000}
	member, compacted, err := CompactIfNeeded(t.Context(), eng.rdb, provider.Gateway, room, member, nil, messages, models, turnID)
	if err != nil || !compacted {
		t.Fatalf("CompactIfNeeded returned compacted=%t, err=%v", compacted, err)
	}
	state := member.ActorState
	if skills := state.RetainedSkills; len(skills) != 1 || skills[0].Content != newer {
		t.Fatalf("compaction retained %+v, want only the complete newer skill", skills)
	}
	if cache := state.PromptCache; cache == nil || cache.Baseline == nil || cache.LastEmitted == nil ||
		!slices.Equal(cache.Baseline.RetainedSkills, state.RetainedSkills) ||
		!slices.Equal(cache.LastEmitted.RetainedSkills, state.RetainedSkills) || len(cache.Injections) != 0 {
		t.Fatal("the compaction epoch must baseline the newer skill without a turn delta")
	}

	submitSkillRetentionTurn(t, eng, room.ID, "after compaction")
	requests = mock.streamMessages(t, 4)
	prompt := requests[2]
	if prefix := prompt[0].TextContent(); !strings.Contains(prefix, newer) || strings.Contains(prefix, older) {
		t.Fatal("the new system prompt must include the newer skill verbatim and drop the older skill")
	}
	for _, msg := range prompt[1:] {
		if strings.Contains(msg.TextContent(), "Newly Loaded Agent Skills") {
			t.Fatal("the compacted skill was re-emitted in a turn delta")
		}
	}
	results := skillToolResults(requests[3])
	if len(results) != 2 || results[1] != older {
		t.Fatal("the first load of the dropped skill must return its full body again")
	}
	assertSkillReuseNotice(t, results[0], "b", newer)
}

func TestSkillRetentionReusesEachResourcePathIndependently(t *testing.T) {
	mock := &skillRetentionGateway{
		rounds: [][]string{{"garden", "GARDEN", "garden"}, nil, {"Garden", "Garden"}, nil},
		paths: map[int][]string{
			0: {"", `references\guide.md`, "./references/guide.md"},
			2: {"references/guide.md", "."},
		},
	}
	eng, room, skillDir := newSkillRetentionFixture(t, mock, domain.RoomModeDirect)
	const body = "---\nname: Garden\n---\nPlant seed.\n"
	const guide = "  Water the seedlings.\r\n"
	writeRetentionSkill(t, skillDir, "garden", body)
	refDir := filepath.Join(skillDir, "garden", "references")
	if err := os.MkdirAll(refDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(refDir, "guide.md"), []byte(guide), 0o644); err != nil {
		t.Fatal(err)
	}
	submitSkillRetentionTurn(t, eng, room.ID, "Get both resources.")
	usage, err := eng.rdb.Usage().Summarize(t.Context(), room.ID)
	if err != nil || usage.Totals.Calls != 2 || usage.Totals.TotalTokens != 14 || len(usage.ByCategory) != 1 || usage.ByCategory[0].Category != "chat" {
		t.Fatalf("usage for the tool and final rounds = %+v, err=%v", usage, err)
	}
	requests := mock.streamMessages(t, 2)
	got := skillToolResults(requests[1])
	want := []string{body, guide, formatSkillReuseNotice("Garden", "references/guide.md", skillContentDigest(guide))}
	if !slices.Equal(got, want) {
		t.Fatalf("first turn resource results = %q, want %q", got, want)
	}
	member := skillRetentionMember(t, eng, room.ID)
	skills := member.ActorState.RetainedSkills
	if len(skills) != 2 || skills[0].Path != "SKILL.md" || skills[1].Path != "references/guide.md" ||
		skills[0].Name != "Garden" || skills[1].Name != "Garden" || skills[0].Content != body || skills[1].Content != guide {
		t.Fatalf("retained resources = %+v", skills)
	}
	submitSkillRetentionTurn(t, eng, room.ID, "Reuse both resources.")
	requests = mock.streamMessages(t, 4)
	got = skillToolResults(requests[3])
	want = []string{
		formatSkillReuseNotice("Garden", "references/guide.md", skillContentDigest(guide)),
		formatSkillReuseNotice("Garden", "SKILL.md", skillContentDigest(body)),
	}
	if !slices.Equal(got, want) {
		t.Fatalf("second turn resource results = %q, want %q", got, want)
	}
}

type skillRetentionGateway struct {
	rounds [][]string
	paths  map[int][]string
	mu     sync.Mutex
	index  int
	chats  []skillRetentionChat
}

type skillRetentionChat struct {
	Stream   bool                  `json:"stream"`
	Messages []llmprovider.Message `json:"messages"`
}

func (g *skillRetentionGateway) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/v1/models":
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":[{"id":"chat-1","context_length":32768}]}`)
	case "/v1/chat/completions":
		var req skillRetentionChat
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		g.mu.Lock()
		g.chats = append(g.chats, req)
		index := g.index
		if req.Stream {
			g.index++
		}
		g.mu.Unlock()
		if !req.Stream {
			w.Header().Set("Content-Type", "application/json")
			content := "[]"
			if len(req.Messages) > 0 && strings.Contains(req.Messages[0].TextContent(), "running memory summary") {
				content = "Summarized conversation."
			}
			_, _ = fmt.Fprintf(w, `{"choices":[{"index":0,"message":{"role":"assistant","content":%q},"finish_reason":"stop"}]}`, content)
			return
		}
		if index >= len(g.rounds) {
			http.Error(w, "unexpected streaming request", http.StatusBadRequest)
			return
		}
		delta := llmprovider.Message{Role: llmprovider.RoleAssistant, Content: "Done."}
		finish := "stop"
		if names := g.rounds[index]; len(names) > 0 {
			delta.Content = ""
			finish = "tool_calls"
			for i, name := range names {
				argsMap := map[string]string{"name": name}
				if paths := g.paths[index]; i < len(paths) {
					argsMap["path"] = paths[i]
				}
				args, _ := json.Marshal(argsMap)
				delta.ToolCalls = append(delta.ToolCalls, llmprovider.ToolCall{
					Index: i,
					ID:    fmt.Sprintf("call_%d_%d", index, i),
					Type:  llmprovider.ToolTypeFunction,
					Function: llmprovider.FunctionCall{
						Name: skillToolName, Arguments: string(args),
					},
				})
			}
		}
		chunk, _ := json.Marshal(delta)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprintf(w, "data: {\"choices\":[{\"index\":0,\"delta\":%s,\"finish_reason\":%q}]}\n\ndata: {\"usage\":{\"prompt_tokens\":5,\"completion_tokens\":2}}\n\ndata: [DONE]\n\n", chunk, finish)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (g *skillRetentionGateway) streamMessages(t *testing.T, want int) [][]llmprovider.Message {
	t.Helper()
	g.mu.Lock()
	defer g.mu.Unlock()
	var messages [][]llmprovider.Message
	for _, chat := range g.chats {
		if chat.Stream {
			if len(chat.Messages) == 0 {
				t.Fatal("gateway received a streaming request without messages")
			}
			messages = append(messages, chat.Messages)
		}
	}
	if len(messages) != want {
		t.Fatalf("streaming requests = %d, want %d", len(messages), want)
	}
	return messages
}

type skillRetentionProviders struct{ snapshot ProviderSnapshot }

func (p skillRetentionProviders) Snapshot() ProviderSnapshot { return p.snapshot }

func newSkillRetentionFixture(t *testing.T, mock *skillRetentionGateway, mode domain.RoomMode) (*Engine, domain.Room, string) {
	t.Helper()
	srv := httptest.NewServer(mock)
	t.Cleanup(srv.Close)
	dir := t.TempDir()
	rdb, err := sqlite.Open(t.Context(), filepath.Join(dir, "q.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rdb.Close() })
	blobs, err := localfs.Open(filepath.Join(dir, "blobs"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = blobs.Close() })

	cfg := config.Default()
	cfg.Tools.ApprovalMode = domain.ApprovalBypass
	cfg.LLM.Roles.ChatModel = "mock/chat-1"
	cfg.LLM.Providers = []gateway.ProviderConfig{{ID: "mock", Type: "openai-compatible", Enabled: true, BaseURL: srv.URL + "/v1"}}
	gw, err := gateway.NewContext(t.Context(), cfg.GatewayConfig())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = gw.Close() })
	persona, err := rdb.Personas().Create(t.Context(), domain.Persona{Name: "Alex"})
	if err != nil {
		t.Fatal(err)
	}
	char, err := rdb.Characters().Create(t.Context(), domain.Character{Name: "Noa"})
	if err != nil {
		t.Fatal(err)
	}
	room, err := rdb.Rooms().Create(t.Context(), domain.Room{
		Title: "Skill retention", Mode: mode, PersonaID: persona.ID, PersonaSnapshot: persona, MaxTurnsPerInput: 1,
	}, []domain.RoomMember{{CharacterID: char.ID, CharacterSnapshot: char, Active: true}})
	if err != nil {
		t.Fatal(err)
	}
	skillDir := filepath.Join(dir, "skills")
	eng := NewEngine(rdb, nil, skillRetentionProviders{ProviderSnapshot{Config: cfg, Gateway: gw}}, nil)
	eng.SetTools(task.NewRegistry(task.RegistryDeps{
		RDB:    rdb,
		Skills: task.NewSkillStore(skillDir),
		Loom:   task.NewLoomStore(rdb, blobs, 64<<20),
	}), dir)
	t.Cleanup(eng.Close)
	return eng, room, skillDir
}

func writeRetentionSkill(t *testing.T, root, name, content string) {
	t.Helper()
	dir := filepath.Join(root, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func submitSkillRetentionTurn(t *testing.T, eng *Engine, roomID, input string) string {
	t.Helper()
	events, unsubscribe := eng.Events().Subscribe(roomID, 0)
	defer unsubscribe()
	submitted, err := eng.SubmitTurn(t.Context(), roomID, SubmitTurnRequest{RequestID: domain.NewID(), Text: input})
	if err != nil {
		t.Fatal(err)
	}
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for {
		select {
		case event := <-events:
			switch event.Type {
			case "turn.completed":
				return submitted.Turn.ID
			case "turn.failed", "approval.required", "question.required":
				t.Fatalf("unexpected event while waiting for turn completion: %s %+v", event.Type, event.Data)
			}
		case <-timer.C:
			t.Fatal("timed out waiting for turn completion")
		}
	}
}

func skillRetentionMember(t *testing.T, eng *Engine, roomID string) domain.RoomMember {
	t.Helper()
	members, err := eng.rdb.Rooms().ListMembers(t.Context(), roomID)
	if err != nil || len(members) != 1 {
		t.Fatalf("ListMembers returned %d members, err=%v", len(members), err)
	}
	return members[0]
}

func skillToolResults(messages []llmprovider.Message) []string {
	var results []string
	for _, message := range messages {
		if message.Role == llmprovider.RoleTool {
			results = append(results, message.TextContent())
		}
	}
	return results
}

func assertSkillReuseNotice(t *testing.T, content, name, body string) {
	t.Helper()
	var notice struct {
		Skill struct {
			Name   string `json:"name"`
			Digest string `json:"digest"`
		} `json:"skill"`
		Path    string `json:"path"`
		Reused  bool   `json:"already_in_context"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal([]byte(content), &notice); err != nil {
		t.Fatalf("tool result is not a JSON reuse notice: %v", err)
	}
	if !notice.Reused || notice.Skill.Name != name || notice.Skill.Digest != skillContentDigest(body) ||
		notice.Path != "SKILL.md" || notice.Message == "" || len(content) > 512 {
		t.Fatalf("invalid skill reuse notice for %q: %s", name, content)
	}
}

func retainedSkillInjection(t *testing.T, messages []llmprovider.Message, body string) string {
	t.Helper()
	var injection string
	for _, msg := range messages {
		content := msg.TextContent()
		if !strings.Contains(content, body) {
			continue
		}
		if injection != "" || msg.Role != llmprovider.RoleUser || !strings.Contains(content, "<turn_context>\nNewly Loaded Agent Skills") {
			t.Fatal("the complete skill body must be emitted once as a turn context delta")
		}
		injection = content
	}
	if injection == "" {
		t.Fatal("no turn context delta contained the complete skill body")
	}
	return injection
}
