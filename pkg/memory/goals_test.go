package memory_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	sdk "github.com/snowmerak/decisions"
	"github.com/snowmerak/q/v2/pkg/domain"
	llmprovider "github.com/snowmerak/q/v2/pkg/llm"
	"github.com/snowmerak/q/v2/pkg/memory"
)

func TestInitialGoalsNormalizeAndSeed(t *testing.T) {
	longText := strings.Repeat("나", 301)
	in := domain.InitialGoals{Long: []string{"  ", " " + longText + " ", "a", "b", "c", "d", "e", "f"}, Medium: []string{"  Collect seeds. "}}
	normalized := memory.NormalizeInitialGoals(in)
	if len(normalized.Long) != memory.MaxActiveLongGoals || utf8.RuneCountInString(normalized.Long[0]) != 300 ||
		!slices.Equal(normalized.Medium, []string{"Collect seeds."}) {
		t.Fatalf("normalization = %+v", normalized)
	}
	goals := memory.SeedInitialGoals(in, 12)
	if len(goals) != 7 || goals[0].ID != "g-init-long-1" || goals[6].ID != "g-init-medium-1" ||
		goals[6].Status != domain.GoalStatusActive || goals[6].CreatedAt != 12 {
		t.Fatalf("seeded goals = %+v", goals)
	}
}

func TestGoalEditValidationAndApplication(t *testing.T) {
	current := memory.SeedInitialGoals(domain.InitialGoals{
		Long: []string{"start", "b", "c", "d", "e", "f"}, Medium: []string{"replace"},
	}, 10)
	add := memory.GoalEdit{Op: "add", Horizon: domain.GoalHorizonLong, Text: " Keep a journal. "}
	for _, edits := range [][]memory.GoalEdit{
		{add}, {{Op: "update", ID: "missing", Text: "x"}}, {{Op: "add", Text: "x", Horizon: "short"}},
		{{Op: "update", ID: current[0].ID}}, {{Op: "update", ID: current[0].ID, Text: strings.Repeat("나", 301)}},
		{{Op: "remove", ID: current[0].ID}, {Op: "clear", ID: current[0].ID}},
		{{Op: "clear", ID: current[0].ID}, {Op: "update", ID: current[0].ID, Text: "x"}}, make([]memory.GoalEdit, 17),
	} {
		if _, err := memory.ValidateGoalEdits(current, edits); err == nil {
			t.Errorf("accepted invalid edits %+v", edits)
		}
	}
	edits, err := memory.ValidateGoalEdits(current, []memory.GoalEdit{
		add, {Op: "clear", ID: current[0].ID}, {Op: "update", ID: current[1].ID, Text: " new text "}, {Op: "remove", ID: current[6].ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	got, changed := memory.ApplyGoalEdits(current, edits, 20)
	if !changed || len(got) != 7 || got[0].ClearedAt == nil || *got[0].ClearedAt != 20 || got[1].Text != "new text" ||
		got[6].ID == "" || got[6].CreatedAt != 20 || got[6].Text != "Keep a journal." || current[0].ClearedAt != nil {
		t.Fatalf("applied goals = %+v, changed=%t, original=%+v", got, changed, current)
	}
	if rendered := memory.RenderGoals(got); !strings.Contains(rendered, "Long-term:\n- start [cleared]\n- new text") || !strings.Contains(rendered, "Medium-term:") {
		t.Fatalf("rendered goals = %q", rendered)
	}
	if active := memory.PurgeClearedGoals(got); len(active) != 6 || active[0].ID != got[1].ID {
		t.Fatalf("active goals = %+v", active)
	}
	if _, changed := memory.ApplyGoalEdits(got, []memory.GoalEdit{{Op: "clear", ID: got[0].ID}}, 30); changed {
		t.Fatal("repeated clear changed the goal")
	}
}

func TestUpdateGoalsDecisionGateAndAtomicEdits(t *testing.T) {
	current := memory.SeedInitialGoals(domain.InitialGoals{Long: []string{"Open an observatory"}}, 1)
	params := memory.UpdateGoalsParams{
		Identity: "Character: Ada", CurrentGoals: current, ConfirmedText: "The observatory opened today.",
		DecisionModel: "decision", MemoryModel: "memory", NowMS: 50,
	}
	choice, payload, calls := "no", "", 0
	deps := memory.Deps{
		Decisions: &stubDecisions{fn: func(_ context.Context, model string, _ sdk.Input, questions sdk.Questions) (*sdk.Response, error) {
			q, ok := questions["goals_changed"].(sdk.ChoicesQuestion)
			if model != "decision" || !ok || len(q.Choices) != 2 || q.Choices[0].Value != "yes" || q.Choices[1].Value != "no" {
				t.Fatalf("unexpected goal gate: %+v", questions)
			}
			return &sdk.Response{Answers: map[string]sdk.Answer{"goals_changed": sdk.ChoiceAnswer{Choice: choice}}}, nil
		}},
		Chat: &stubChat{fn: func(_ context.Context, req llmprovider.ChatRequest) (*llmprovider.ChatResponse, error) {
			calls++
			if req.Model != "memory" || !strings.Contains(req.Messages[1].TextContent(), current[0].ID) ||
				!strings.Contains(req.Messages[1].TextContent(), params.ConfirmedText) {
				t.Fatalf("unexpected goal prompt: %+v", req)
			}
			return &llmprovider.ChatResponse{Choices: []llmprovider.Choice{{Message: llmprovider.Message{Content: payload}}}}, nil
		}},
	}
	if _, changed, err := memory.UpdateGoals(t.Context(), deps, params); err != nil || changed || calls != 0 {
		t.Fatalf("negative gate: changed=%t, calls=%d, err=%v", changed, calls, err)
	}
	choice = "yes"
	payload = `[{"op":"clear","id":"g-init-long-1"},{"op":"remove","id":"missing"}]`
	if got, changed, err := memory.UpdateGoals(t.Context(), deps, params); err == nil || changed || !slices.Equal(got, current) || current[0].ClearedAt != nil || calls != 1 {
		t.Fatalf("invalid edit batch: goals=%+v, changed=%t, calls=%d, err=%v", got, changed, calls, err)
	}
	payload = "```json\n" + `[{"op":"clear","id":"g-init-long-1"}]` + "\n```"
	if got, changed, err := memory.UpdateGoals(t.Context(), deps, params); err != nil || !changed || got[0].Status != domain.GoalStatusCleared || calls != 2 {
		t.Fatalf("valid edit batch: goals=%+v, changed=%t, calls=%d, err=%v", got, changed, calls, err)
	}
	deps.Decisions = nil
	if _, changed, err := memory.UpdateGoals(t.Context(), deps, params); err != nil || !changed || calls != 3 {
		t.Fatalf("optional gate: changed=%t, calls=%d, err=%v", changed, calls, err)
	}
}
