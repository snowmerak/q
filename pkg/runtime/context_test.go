package runtime

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/snowmerak/q/v2/pkg/app/config"
	"github.com/snowmerak/q/v2/pkg/domain"
	llmprovider "github.com/snowmerak/q/v2/pkg/llm"
	"github.com/snowmerak/q/v2/pkg/memory"
	"github.com/snowmerak/q/v2/pkg/storage/rdb/sqlite"
)

func TestResolveModelsReasoningEffortHierarchy(t *testing.T) {
	cfg := config.Default()
	cfg.LLM.Roles = config.LLMRolesConfig{
		ChatModel:             "openai/chat-global",
		ChatReasoningEffort:   "low",
		MemoryModel:           "openai/mem-global",
		MemoryReasoningEffort: "minimal",
	}

	// Global defaults only
	resGlobal := ResolveModels(context.Background(), cfg, domain.Room{}, domain.Character{}, nil)
	if resGlobal.ReasoningEffort != "low" || resGlobal.MemoryReasoningEffort != "minimal" {
		t.Fatalf("expected global reasoning defaults (low, minimal), got (%q, %q)", resGlobal.ReasoningEffort, resGlobal.MemoryReasoningEffort)
	}

	// Character overrides global
	char := domain.Character{
		ModelPrefs: &domain.ModelPrefs{
			ReasoningEffort:       "medium",
			MemoryReasoningEffort: "high",
		},
	}
	resChar := ResolveModels(context.Background(), cfg, domain.Room{}, char, nil)
	if resChar.ReasoningEffort != "medium" || resChar.MemoryReasoningEffort != "high" {
		t.Fatalf("expected character reasoning overrides (medium, high), got (%q, %q)", resChar.ReasoningEffort, resChar.MemoryReasoningEffort)
	}

	// Room overrides character
	room := domain.Room{
		ModelOverrides: &domain.ModelPrefs{
			ReasoningEffort:       "xhigh",
			MemoryReasoningEffort: "medium",
		},
	}
	resRoom := ResolveModels(context.Background(), cfg, room, char, nil)
	if resRoom.ReasoningEffort != "xhigh" || resRoom.MemoryReasoningEffort != "medium" {
		t.Fatalf("expected room reasoning overrides (xhigh, medium), got (%q, %q)", resRoom.ReasoningEffort, resRoom.MemoryReasoningEffort)
	}
}

func TestResolveModelsACPMode(t *testing.T) {
	cfg := config.Default()
	char := domain.Character{ModelPrefs: &domain.ModelPrefs{ACPMode: " character "}}
	for _, tt := range []struct {
		prefs *domain.ModelPrefs
		want  string
	}{
		{nil, "character"},
		{&domain.ModelPrefs{ACPMode: "  "}, "character"},
		{&domain.ModelPrefs{ACPMode: " room "}, "room"},
	} {
		room := domain.Room{ModelOverrides: tt.prefs}
		if got := ResolveModels(t.Context(), cfg, room, char, nil).ACPMode; got != tt.want {
			t.Errorf("ACP mode with room prefs %+v = %q, want %q", tt.prefs, got, tt.want)
		}
	}
}

type compactTestChat struct{}

func (compactTestChat) Chat(_ context.Context, req llmprovider.ChatRequest) (*llmprovider.ChatResponse, error) {
	text := "[]"
	if strings.Contains(req.Messages[0].TextContent(), "running memory summary") {
		text = "Earlier events."
	}
	return &llmprovider.ChatResponse{Choices: []llmprovider.Choice{{Message: llmprovider.Message{Content: text}}}}, nil
}

func TestPromptGoalsAndRecallEpoch(t *testing.T) {
	ctx := t.Context()
	rdb, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rdb.Close() }()
	persona, err := rdb.Personas().Create(ctx, domain.Persona{Name: "Player"})
	if err != nil {
		t.Fatal(err)
	}
	ch, err := rdb.Characters().Create(ctx, domain.Character{Name: "Aria"})
	if err != nil {
		t.Fatal(err)
	}
	goals := memory.SeedInitialGoals(domain.InitialGoals{
		Long: []string{"Restore the library"}, Medium: []string{"Recover the key"},
	}, 1)
	member := domain.RoomMember{CharacterID: ch.ID, CharacterSnapshot: ch, Active: true, ActorState: domain.ActorState{Goals: goals}}
	room, err := rdb.Rooms().Create(ctx, domain.Room{Title: "Library", Mode: domain.RoomModeDirect, PersonaID: persona.ID}, []domain.RoomMember{member})
	if err != nil {
		t.Fatal(err)
	}
	member.RoomID = room.ID
	msgs := []domain.Message{{Seq: 1, Role: domain.MessageRoleUser, Content: "A map.", ObservedBy: []string{ch.ID}}}
	member, err = PrepareAppendOnlyContext(ctx, rdb, room, member, []memory.RecalledItem{
		{ID: "mem-1", Kind: "memory", Text: "A library map."}, {ID: "skill-1", Kind: "skill", Text: "Skill hint."},
		{ID: "", Kind: "speech", Text: "No ID."}, {ID: "mem-1", Kind: "memory", Text: "Same ID."},
	}, msgs)
	if err != nil || !slices.Equal(member.ActorState.PromptCache.RecalledIDs, []string{"mem-1"}) {
		t.Fatalf("initial prompt cache = %+v, err=%v", member.ActorState.PromptCache, err)
	}
	member, err = PrepareAppendOnlyContext(ctx, rdb, room, member, []memory.RecalledItem{{ID: "discarded", Kind: "memory", Text: "Already anchored."}}, msgs)
	if err != nil || !slices.Equal(member.ActorState.PromptCache.RecalledIDs, []string{"mem-1"}) {
		t.Fatalf("reused anchor cache = %+v, err=%v", member.ActorState.PromptCache, err)
	}
	member.ActorState.Goals, _ = memory.ApplyGoalEdits(goals, []memory.GoalEdit{{Op: "clear", ID: goals[1].ID}}, 2)
	if err := rdb.Rooms().UpsertMember(ctx, member); err != nil {
		t.Fatal(err)
	}
	msgs = append(msgs, domain.Message{Seq: 2, Role: domain.MessageRoleUser, Content: "Found it.", ObservedBy: []string{ch.ID}})
	member, err = PrepareAppendOnlyContext(ctx, rdb, room, member, []memory.RecalledItem{
		{ID: "chunk-1", Kind: "knowledge", Text: "The keeper's notes."},
	}, msgs)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := rdb.Rooms().ListMembers(ctx, room.ID)
	if err != nil || len(stored) != 1 || !slices.Equal(stored[0].ActorState.PromptCache.RecalledIDs, []string{"mem-1", "chunk-1"}) {
		t.Fatalf("persisted recall IDs = %+v, err=%v", stored, err)
	}
	pc := member.ActorState.PromptCache
	cloned := clonePromptCache(pc)
	cloned.RecalledIDs[0] = "different"
	if pc.RecalledIDs[0] != "mem-1" || !goalsEqual(cloned.LastEmitted.Goals, pc.LastEmitted.Goals) {
		t.Fatal("cache clone changed the original or failed value equality")
	}
	*cloned.LastEmitted.Goals[1].ClearedAt = 99
	if *pc.LastEmitted.Goals[1].ClearedAt != 2 || goalsEqual(cloned.LastEmitted.Goals, pc.LastEmitted.Goals) {
		t.Fatal("goal timestamp was aliased or ignored by comparison")
	}
	prompt, err := BuildActorPrompt(room, member, nil, msgs, 4000)
	if err != nil || !strings.Contains(prompt.Messages[0].TextContent(), "Goals:\nLong-term:\n- Restore the library") ||
		!strings.Contains(pc.Injections[1].Content, "Updated Goals:\nLong-term:\n- Restore the library\nMedium-term:\n- Recover the key [cleared]") {
		t.Fatalf("prompt and deltas = %+v %+v, err=%v", prompt, pc.Injections, err)
	}
	cur, compacted, err := CompactMemberNow(ctx, rdb, compactTestChat{}, room, member, msgs, ResolvedModels{MemoryModel: "memory", ContextWindow: 4000})
	if err != nil || !compacted || cur.ActorState.CompactedThroughSeq != 1 || len(cur.ActorState.Goals) != 1 ||
		cur.ActorState.PromptCache.EpochSeq != 1 || cur.ActorState.PromptCache.RecalledIDs != nil ||
		len(cur.ActorState.PromptCache.Baseline.Goals) != 1 {
		t.Fatalf("compacted state = %+v, compacted=%t, err=%v", cur.ActorState, compacted, err)
	}
	cur, err = PrepareAppendOnlyContext(ctx, rdb, room, cur, []memory.RecalledItem{{ID: "mem-1", Kind: "memory", Text: "Eligible in a new epoch."}}, msgs)
	if err != nil || !slices.Equal(cur.ActorState.PromptCache.RecalledIDs, []string{"mem-1"}) {
		t.Fatalf("new recall epoch = %+v, err=%v", cur.ActorState.PromptCache, err)
	}
}

func TestBuildActorPromptIncludesSynchronousExecutionModel(t *testing.T) {
	member := domain.RoomMember{
		CharacterID: "char-1",
		Active:      true,
		CharacterSnapshot: domain.Character{
			ID:   "char-1",
			Name: "지안",
		},
	}

	directPrompt, err := BuildActorPrompt(domain.Room{
		ID:   "room-direct",
		Mode: domain.RoomModeDirect,
	}, member, nil, nil, 4000)
	if err != nil {
		t.Fatalf("BuildActorPrompt direct: %v", err)
	}
	directSys := directPrompt.Messages[0].TextContent()
	if !strings.Contains(directSys, "synchronous, turn-based") || !strings.Contains(directSys, "nothing continues running in the background") {
		t.Fatalf("direct prompt missing synchronous execution guidance:\n%s", directSys)
	}
	if strings.Contains(directSys, "Group turns are strictly sequential") {
		t.Fatalf("direct prompt should not include group sequential rule:\n%s", directSys)
	}
	if strings.Contains(strings.ToLower(directSys), "cannot initiate") || strings.Contains(strings.ToLower(directSys), "proactive") {
		t.Fatalf("prompt should not restrict proactive messaging:\n%s", directSys)
	}

	groupPrompt, err := BuildActorPrompt(domain.Room{
		ID:   "room-group",
		Mode: domain.RoomModeGroup,
	}, member, nil, nil, 4000)
	if err != nil {
		t.Fatalf("BuildActorPrompt group: %v", err)
	}
	groupSys := groupPrompt.Messages[0].TextContent()
	if !strings.Contains(groupSys, "synchronous, turn-based") || !strings.Contains(groupSys, "Group turns are strictly sequential") {
		t.Fatalf("group prompt missing sequential group guidance:\n%s", groupSys)
	}
}
