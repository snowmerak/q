package memory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	sdk "github.com/snowmerak/decisions"
	"github.com/snowmerak/q/v2/pkg/domain"
	llmprovider "github.com/snowmerak/q/v2/pkg/llm"
)

const (
	MaxActiveLongGoals   = 6
	MaxActiveMediumGoals = 8
	maxGoalEdits         = 16
	maxGoalTextRunes     = 300
)

func NormalizeInitialGoals(in domain.InitialGoals) domain.InitialGoals {
	return domain.InitialGoals{
		Long:   normalizeGoalTexts(in.Long, MaxActiveLongGoals),
		Medium: normalizeGoalTexts(in.Medium, MaxActiveMediumGoals),
	}
}

func normalizeGoalTexts(texts []string, limit int) []string {
	var out []string
	for _, text := range texts {
		if text = strings.TrimSpace(text); text == "" {
			continue
		}
		text, _ = TruncateRunes(text, maxGoalTextRunes)
		out = append(out, strings.TrimSpace(text))
		if len(out) == limit {
			break
		}
	}
	return out
}

func SeedInitialGoals(in domain.InitialGoals, nowMS int64) []domain.CharacterGoal {
	in = NormalizeInitialGoals(in)
	var goals []domain.CharacterGoal
	for _, group := range []struct {
		horizon domain.GoalHorizon
		texts   []string
	}{{domain.GoalHorizonLong, in.Long}, {domain.GoalHorizonMedium, in.Medium}} {
		for i, text := range group.texts {
			goals = append(goals, domain.CharacterGoal{
				ID: fmt.Sprintf("g-init-%s-%d", group.horizon, i+1), Horizon: group.horizon,
				Text: text, Status: domain.GoalStatusActive, CreatedAt: nowMS,
			})
		}
	}
	return goals
}

func RenderGoals(goals []domain.CharacterGoal) string {
	if len(goals) == 0 {
		return ""
	}
	var out strings.Builder
	for _, group := range []struct {
		horizon domain.GoalHorizon
		heading string
	}{{domain.GoalHorizonLong, "Long-term:"}, {domain.GoalHorizonMedium, "Medium-term:"}} {
		out.WriteString(group.heading + "\n")
		for _, goal := range goals {
			if goal.Horizon != group.horizon {
				continue
			}
			out.WriteString("- " + goal.Text)
			if goal.Status == domain.GoalStatusCleared {
				out.WriteString(" [cleared]")
			}
			out.WriteByte('\n')
		}
	}
	return strings.TrimSuffix(out.String(), "\n")
}

func PurgeClearedGoals(goals []domain.CharacterGoal) []domain.CharacterGoal {
	var active []domain.CharacterGoal
	for _, goal := range goals {
		if goal.Status == domain.GoalStatusActive {
			active = append(active, goal)
		}
	}
	return active
}

type GoalEdit struct {
	Op      string             `json:"op"`
	ID      string             `json:"id,omitempty"`
	Horizon domain.GoalHorizon `json:"horizon,omitempty"`
	Text    string             `json:"text,omitempty"`
}

func goalIndex(goals []domain.CharacterGoal, id string) int {
	if id == "" {
		return -1
	}
	return slices.IndexFunc(goals, func(g domain.CharacterGoal) bool { return g.ID == id })
}

func ValidateGoalEdits(current []domain.CharacterGoal, edits []GoalEdit) ([]GoalEdit, error) {
	if len(edits) > maxGoalEdits {
		return nil, fmt.Errorf("at most %d goal edits are allowed", maxGoalEdits)
	}
	goals := slices.Clone(current)
	normalized := slices.Clone(edits)
	for i, edit := range normalized {
		edit.Text = strings.TrimSpace(edit.Text)
		idx := goalIndex(goals, edit.ID)
		validHorizon := edit.Horizon == domain.GoalHorizonLong || edit.Horizon == domain.GoalHorizonMedium
		switch edit.Op {
		case "add":
			if edit.ID != "" || !validHorizon || edit.Text == "" || utf8.RuneCountInString(edit.Text) > maxGoalTextRunes {
				return nil, fmt.Errorf("goal edit %d: add requires an empty ID, a valid horizon, and text of 1 to %d runes", i+1, maxGoalTextRunes)
			}
		case "update":
			if idx < 0 || goals[idx].Status != domain.GoalStatusActive {
				return nil, fmt.Errorf("goal edit %d: update requires an active goal ID", i+1)
			}
			if (edit.Horizon != "" && !validHorizon) || (edit.Text == "" && !validHorizon) || utf8.RuneCountInString(edit.Text) > maxGoalTextRunes {
				return nil, fmt.Errorf("goal edit %d: update requires a valid horizon or text of 1 to %d runes", i+1, maxGoalTextRunes)
			}
		case "clear", "remove":
			if idx < 0 {
				return nil, fmt.Errorf("goal edit %d: %s requires an existing goal ID", i+1, edit.Op)
			}
		default:
			return nil, fmt.Errorf("goal edit %d: unknown operation %q", i+1, edit.Op)
		}
		normalized[i] = edit
		goals = applyGoalEdit(goals, edit, idx, "", 0)
	}
	var long, medium int
	for _, goal := range goals {
		if goal.Status == domain.GoalStatusActive {
			switch goal.Horizon {
			case domain.GoalHorizonLong:
				long++
			case domain.GoalHorizonMedium:
				medium++
			}
		}
	}
	if long > MaxActiveLongGoals || medium > MaxActiveMediumGoals {
		return nil, fmt.Errorf("at most %d long-term and %d medium-term active goals are allowed", MaxActiveLongGoals, MaxActiveMediumGoals)
	}
	return normalized, nil
}

func applyGoalEdit(goals []domain.CharacterGoal, edit GoalEdit, idx int, newID string, nowMS int64) []domain.CharacterGoal {
	switch edit.Op {
	case "add":
		goals = append(goals, domain.CharacterGoal{
			ID: newID, Horizon: edit.Horizon, Text: edit.Text, Status: domain.GoalStatusActive, CreatedAt: nowMS,
		})
	case "update":
		if edit.Horizon != "" {
			goals[idx].Horizon = edit.Horizon
		}
		if edit.Text != "" {
			goals[idx].Text = edit.Text
		}
	case "clear":
		if goals[idx].Status != domain.GoalStatusCleared {
			goals[idx].Status = domain.GoalStatusCleared
			goals[idx].ClearedAt = &nowMS
		}
	case "remove":
		goals = slices.Delete(goals, idx, idx+1)
	}
	return goals
}

func ApplyGoalEdits(current []domain.CharacterGoal, edits []GoalEdit, nowMS int64) ([]domain.CharacterGoal, bool) {
	goals := slices.Clone(current)
	for _, edit := range edits {
		var newID string
		if edit.Op == "add" {
			newID = "g-" + domain.NewID()
		}
		goals = applyGoalEdit(goals, edit, goalIndex(goals, edit.ID), newID, nowMS)
	}
	if slices.Equal(current, goals) {
		return current, false
	}
	return goals, true
}

type UpdateGoalsParams struct {
	Identity        string
	CurrentGoals    []domain.CharacterGoal
	ConfirmedText   string
	DecisionModel   string
	MemoryModel     string
	ReasoningEffort string
	NowMS           int64
}

func UpdateGoals(ctx context.Context, deps Deps, params UpdateGoalsParams) ([]domain.CharacterGoal, bool, error) {
	current := params.CurrentGoals
	payload := map[string]any{
		"character": params.Identity, "current_goals": current, "recent_turn": params.ConfirmedText,
	}
	if deps.Decisions != nil && params.DecisionModel != "" {
		resp, err := deps.Decisions.Evaluate(ctx, params.DecisionModel, sdk.Input{State: payload}, sdk.Questions{
			"goals_changed": sdk.ChoicesQuestion{
				Instructions: "Does the recent turn establish, change, achieve, or abandon one of the character's own long-term or medium-term goals?",
				Choices:      []sdk.Choice{{Value: "yes"}, {Value: "no"}},
			},
		})
		if err != nil {
			return current, false, err
		}
		if resp == nil {
			return current, false, nil
		}
		if answer, ok := resp.Answers["goals_changed"].(sdk.ChoiceAnswer); !ok || answer.Choice != "yes" {
			return current, false, nil
		}
	}
	if deps.Chat == nil || params.MemoryModel == "" {
		return current, false, nil
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return current, false, err
	}
	resp, err := deps.Chat.Chat(ctx, llmprovider.ChatRequest{
		Model: params.MemoryModel, ReasoningEffort: params.ReasoningEffort,
		Messages: []llmprovider.Message{
			{Role: llmprovider.RoleSystem, Content: "Update the character's own long-term and medium-term goals based on the recent turn. Return a JSON array of edits, or [] if no changes are warranted. Use op=add with horizon=long or medium and text, op=update with an active goal's ID and changed text or horizon, op=clear with an existing goal's ID when achieved, or op=remove with its ID when abandoned. Use at most 16 edits, 300 characters per goal, 6 active long-term goals, and 8 active medium-term goals."},
			{Role: llmprovider.RoleUser, Content: string(raw)},
		},
	})
	if err != nil {
		return current, false, err
	}
	if resp == nil || len(resp.Choices) == 0 {
		return current, false, errors.New("goal edits response is empty")
	}
	var edits []GoalEdit
	if err := json.Unmarshal([]byte(ExtractJSON(resp.Choices[0].Message.TextContent())), &edits); err != nil {
		return current, false, fmt.Errorf("decode goal edits: %w", err)
	}
	if edits == nil {
		return current, false, errors.New("goal edits must be a JSON array")
	}
	edits, err = ValidateGoalEdits(current, edits)
	if err != nil {
		return current, false, err
	}
	goals, changed := ApplyGoalEdits(current, edits, params.NowMS)
	return goals, changed, nil
}
