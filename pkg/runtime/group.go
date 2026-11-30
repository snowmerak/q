package runtime

import (
	"context"
	"encoding/json"
	"math"
	"math/rand/v2"
	"strings"

	sdk "github.com/snowmerak/decisions"
	"github.com/snowmerak/q/v2/pkg/domain"
	llmprovider "github.com/snowmerak/q/v2/pkg/llm"
	"github.com/snowmerak/q/v2/pkg/memory"
	"github.com/snowmerak/q/v2/pkg/storage"
)

const defaultGroupMaxTurns = 3

var groupSilenceNarrations = []string{
	"잠시 정적이 흘렀다. 아무도 선뜻 입을 열지 않았다.",
	"대화방에 짧은 침묵이 내려앉았다.",
	"누군가 말을 꺼낼 법도 했지만, 잠시 아무런 대답도 들려오지 않았다.",
	"서로 눈치만 보는 듯, 한동안 조용한 공기가 감돌았다.",
	"메시지 위로 잠깐의 공백만 남았다. 아무도 말을 보태지 않았다.",
	"모두 각자의 생각에 잠긴 듯, 별다른 반응 없이 시간이 흘렀다.",
	"말줄임표처럼 짧은 정적이 이어졌다.",
	"아무도 나서지 않아 대화방은 잠시 고요해졌다.",
}

// GroupSilenceNarrations returns a copy of the preset narrations shown when
// all active group participants choose to wait without speaking.
func GroupSilenceNarrations() []string {
	out := make([]string, len(groupSilenceNarrations))
	copy(out, groupSilenceNarrations)
	return out
}

func pickGroupSilenceNarration() string {
	return groupSilenceNarrations[rand.IntN(len(groupSilenceNarrations))]
}

// EffectiveSpeed computes a group participant's current turn-acquisition speed
// from its base speed, affect state, consecutive-turn damping, and name mentions.
func EffectiveSpeed(member domain.RoomMember, messages []domain.Message) float64 {
	base := member.BaseSpeed
	if base <= 0 {
		base = 50
	}
	speed := float64(base) / 50.0

	if member.ActorState.Self.Stressed {
		speed *= 0.85
	}
	if member.ActorState.Self.Activation > 40 {
		speed *= 1.15
	} else if member.ActorState.Self.Activation < -40 {
		speed *= 0.85
	}

	var latestVisible *domain.Message
	selfStreak := 0
	countingStreak := true
	for i := len(messages) - 1; i >= 0; i-- {
		m := &messages[i]
		if m.Role == domain.MessageRoleSystem || !m.ObservedByActor(member.CharacterID) {
			continue
		}
		if latestVisible == nil {
			latestVisible = m
		}
		if !countingStreak {
			continue
		}
		if m.Role == domain.MessageRoleUser {
			countingStreak = false
			continue
		}
		if m.AuthorID == member.CharacterID {
			selfStreak++
		} else {
			countingStreak = false
		}
	}

	switch {
	case selfStreak == 1:
		speed *= 0.50
	case selfStreak >= 2:
		speed *= 0.20
	}

	if latestVisible != nil && latestVisible.AuthorID != member.CharacterID {
		name := strings.TrimSpace(member.CharacterSnapshot.Name)
		if name != "" && strings.Contains(strings.ToLower(latestVisible.Content), strings.ToLower(name)) {
			speed *= 1.40
		}
	}

	if speed < 0.1 {
		return 0.1
	}
	return speed
}

// ReserveActor advances all eligible active members' pace gauges until at least
// one reaches 1.0, selects the highest-gauge actor, and consumes 1.0 from its gauge.
func ReserveActor(
	members []domain.RoomMember,
	gauges map[string]float64,
	waited []string,
	messages []domain.Message,
) (*domain.RoomMember, map[string]float64) {
	nextGauges := make(map[string]float64, len(members))
	for k, v := range gauges {
		nextGauges[k] = v
	}

	waitedSet := make(map[string]struct{}, len(waited))
	for _, id := range waited {
		waitedSet[id] = struct{}{}
	}

	eligible := make([]domain.RoomMember, 0, len(members))
	speeds := make(map[string]float64, len(members))
	minDT := math.Inf(1)
	for _, m := range members {
		if !m.Active {
			continue
		}
		if _, skip := waitedSet[m.CharacterID]; skip {
			continue
		}
		spd := EffectiveSpeed(m, messages)
		speeds[m.CharacterID] = spd
		g := nextGauges[m.CharacterID]
		dt := 0.0
		if g < 1.0 {
			dt = (1.0 - g) / spd
		}
		if dt < minDT {
			minDT = dt
		}
		eligible = append(eligible, m)
	}
	if len(eligible) == 0 {
		return nil, nextGauges
	}

	selectedIdx := 0
	bestGauge := math.Inf(-1)
	for i, m := range eligible {
		g := nextGauges[m.CharacterID] + minDT*speeds[m.CharacterID]
		nextGauges[m.CharacterID] = g
		if g > bestGauge {
			bestGauge = g
			selectedIdx = i
		}
	}

	chosen := eligible[selectedIdx]
	nextGauges[chosen.CharacterID] = math.Max(0, nextGauges[chosen.CharacterID]-1.0)
	return &chosen, nextGauges
}

func recentVisibleExcerpts(messages []domain.Message, actorID string, limit int) []memory.RecentExcerpt {
	out := make([]memory.RecentExcerpt, 0, limit)
	for i := len(messages) - 1; i >= 0 && len(out) < limit; i-- {
		m := messages[i]
		if m.Role == domain.MessageRoleSystem {
			continue
		}
		if actorID != "" && !m.ObservedByActor(actorID) {
			continue
		}
		out = append(out, memory.RecentExcerpt{
			AuthorName: m.AuthorName,
			Content:    m.Content,
			CreatedAt:  m.CreatedAt,
		})
	}
	for l, r := 0, len(out)-1; l < r; l, r = l+1, r-1 {
		out[l], out[r] = out[r], out[l]
	}
	return out
}

func activeParticipantNames(members []domain.RoomMember) []string {
	names := make([]string, 0, len(members))
	for _, m := range members {
		if !m.Active {
			continue
		}
		if name := strings.TrimSpace(m.CharacterSnapshot.Name); name != "" {
			names = append(names, name)
		}
	}
	return names
}

func waitedMemberNames(members []domain.RoomMember, waitedIDs []string) []string {
	if len(waitedIDs) == 0 {
		return nil
	}
	nameByID := make(map[string]string, len(members))
	for _, m := range members {
		if name := strings.TrimSpace(m.CharacterSnapshot.Name); name != "" {
			nameByID[m.CharacterID] = name
		}
	}
	names := make([]string, 0, len(waitedIDs))
	for _, id := range waitedIDs {
		if name, ok := nameByID[id]; ok {
			names = append(names, name)
		}
	}
	return names
}

type groupParticipantContext struct {
	Name        string `json:"name"`
	Personality string `json:"personality,omitempty"`
	Background  string `json:"background,omitempty"`
	IsSelf      bool   `json:"is_self,omitempty"`
	Waited      bool   `json:"waited,omitempty"`
}

func buildParticipantContexts(members []domain.RoomMember, selfID string, waitedIDs []string) []groupParticipantContext {
	waitedSet := make(map[string]struct{}, len(waitedIDs))
	for _, id := range waitedIDs {
		waitedSet[id] = struct{}{}
	}
	out := make([]groupParticipantContext, 0, len(members))
	for _, m := range members {
		if !m.Active {
			continue
		}
		name := strings.TrimSpace(m.CharacterSnapshot.Name)
		if name == "" {
			continue
		}
		personality, _ := memory.TruncateRunes(strings.TrimSpace(m.CharacterSnapshot.Personality), 400)
		background, _ := memory.TruncateRunes(strings.TrimSpace(m.CharacterSnapshot.Background), 400)
		_, waited := waitedSet[m.CharacterID]
		out = append(out, groupParticipantContext{
			Name:        name,
			Personality: personality,
			Background:  background,
			IsSelf:      m.CharacterID == selfID,
			Waited:      waited,
		})
	}
	return out
}

func latestVisibleSpeaker(messages []domain.Message, actorID string) string {
	for i := len(messages) - 1; i >= 0; i-- {
		m := messages[i]
		if m.Role == domain.MessageRoleSystem {
			continue
		}
		if actorID != "" && !m.ObservedByActor(actorID) {
			continue
		}
		return strings.TrimSpace(m.AuthorName)
	}
	return ""
}

func (e *Engine) evaluateParticipation(
	ctx context.Context,
	dec memory.DecisionEvaluator,
	modelID string,
	room domain.Room,
	member domain.RoomMember,
	activeMembers []domain.RoomMember,
	waitedIDs []string,
	stepsExecuted int,
	messages []domain.Message,
) bool {
	if dec == nil || strings.TrimSpace(modelID) == "" {
		return stepsExecuted < len(activeMembers)
	}
	participants := activeParticipantNames(activeMembers)
	waited := waitedMemberNames(activeMembers, waitedIDs)
	state := map[string]any{
		"room_title":           room.Title,
		"actor_id":             member.CharacterID,
		"actor_name":           member.CharacterSnapshot.Name,
		"personality":          member.CharacterSnapshot.Personality,
		"user_name":            room.PersonaSnapshot.Name,
		"participants":         participants,
		"participant_profiles": buildParticipantContexts(activeMembers, member.CharacterID, waitedIDs),
		"steps_executed":       stepsExecuted,
		"recent":               recentVisibleExcerpts(messages, member.CharacterID, 8),
	}
	if bg := strings.TrimSpace(member.CharacterSnapshot.Background); bg != "" {
		state["background"] = bg
	}
	if userDesc := strings.TrimSpace(room.PersonaSnapshot.Description); userDesc != "" {
		state["user_description"] = userDesc
	}
	if workDir := strings.TrimSpace(room.WorkDir); workDir != "" {
		state["room_work_dir"] = workDir
	}
	if latestUser := strings.TrimSpace(latestUserMessageText(messages)); latestUser != "" {
		state["latest_user_message"] = latestUser
	}
	if lastSpeaker := latestVisibleSpeaker(messages, member.CharacterID); lastSpeaker != "" {
		state["last_speaker"] = lastSpeaker
	}
	if len(waited) > 0 {
		state["waited_members"] = waited
	}
	resp, err := dec.Evaluate(ctx, modelID, sdk.Input{
		State: state,
	}, sdk.Questions{
		"participation": sdk.ChoicesQuestion{
			Instructions: "Decide whether " + member.CharacterSnapshot.Name + " should act now or wait in this group chat. Inspect `participant_profiles` (each active member's personality, background, and `waited` status), `latest_user_message`, `last_speaker`, and `recent`. Choose `wait` to yield when another unwaited participant (`waited: false`) is directly addressed or clearly better suited by role/expertise, or when no further reply is needed. Choose `act` when " + member.CharacterSnapshot.Name + " is addressed, is the most relevant role for the request, or has a distinct point to add after the prior speaker.",
			Choices: []sdk.Choice{
				{Value: "act", Description: "Speak or perform an action because this character is addressed, best suited among active participants, or has something useful to add."},
				{Value: "wait", Description: "Stay quiet or yield the floor to a more suitable unwaited participant, or finish the turn when the conversation can pause for the user."},
			},
		},
	})
	if err != nil {
		if ctx.Err() == nil {
			e.logger.Warn("group participation check failed; using step fallback", "room_id", room.ID, "actor_id", member.CharacterID, "error", err)
		}
		return stepsExecuted == 0
	}
	if resp == nil {
		return stepsExecuted == 0
	}
	ans, ok := resp.Answers["participation"].(sdk.ChoiceAnswer)
	if !ok {
		return stepsExecuted == 0
	}
	return ans.Choice != "wait"
}

func (e *Engine) saveCheckpoint(ctx context.Context, turn *domain.Turn, cp turnCheckpoint) {
	cpBytes, _ := json.Marshal(cp)
	turn.CheckpointJSON = string(cpBytes)
	_ = e.rdb.Turns().Update(ctx, *turn)
}

func (e *Engine) finishCompleted(ctx context.Context, roomID string, turn *domain.Turn, usage *llmprovider.Usage) error {
	nowMS := domain.NowMS()
	turn.Status = domain.TurnStatusCompleted
	turn.CompletedAt = &nowMS
	turn.ErrorCode = ""
	turn.ErrorMessage = ""
	if err := e.rdb.Turns().Update(ctx, *turn); err != nil {
		return err
	}
	donePayload := map[string]any{
		"turn_id": turn.ID,
		"status":  string(domain.TurnStatusCompleted),
	}
	if usage != nil {
		donePayload["usage"] = usage
	}
	e.hub.FinishTurn(roomID, turn.ID)
	e.events.Publish(roomID, "turn.completed", donePayload)
	return nil
}

func (e *Engine) finishGroupSilence(ctx context.Context, roomID string, turn *domain.Turn, usage *llmprovider.Usage) error {
	nowMS := domain.NowMS()
	narration := pickGroupSilenceNarration()
	var committedMsg domain.Message
	nextTurn := *turn
	nextTurn.Status = domain.TurnStatusCompleted
	nextTurn.CompletedAt = &nowMS
	nextTurn.ErrorCode = ""
	nextTurn.ErrorMessage = ""

	if err := e.rdb.Tx(ctx, func(tx storage.RDBTx) error {
		msg, err := tx.Messages().Append(ctx, domain.Message{
			ID:           domain.NewID(),
			RoomID:       roomID,
			TurnID:       turn.ID,
			Role:         domain.MessageRoleSystem,
			Content:      narration,
			MetadataJSON: `{"kind":"group_silence"}`,
			CreatedAt:    nowMS,
		})
		if err != nil {
			return err
		}
		committedMsg = msg
		return tx.Turns().Update(ctx, nextTurn)
	}); err != nil {
		return err
	}

	*turn = nextTurn
	e.events.Publish(roomID, "bubble.completed", map[string]any{
		"turn_id": turn.ID,
		"message": committedMsg,
	})
	donePayload := map[string]any{
		"turn_id": turn.ID,
		"status":  string(domain.TurnStatusCompleted),
	}
	if usage != nil {
		donePayload["usage"] = usage
	}
	e.hub.FinishTurn(roomID, turn.ID)
	e.events.Publish(roomID, "turn.completed", donePayload)
	return nil
}

func (e *Engine) executeGroupTurn(roomID string, turn domain.Turn, specCtx context.Context) {
	baseCtx := context.Background()
	var cp turnCheckpoint
	_ = json.Unmarshal([]byte(turn.CheckpointJSON), &cp)
	var lastUsage *llmprovider.Usage

	for {
		shouldContinue := func() bool {
			if e.hub.IsStopped(roomID, turn.ID) {
				e.finishCancelled(baseCtx, roomID, &turn)
				return false
			}

			room, err := e.rdb.Rooms().Get(baseCtx, roomID)
			if err != nil {
				e.finishFailed(baseCtx, roomID, &turn, "internal", err.Error(), false)
				return false
			}
			members, err := e.rdb.Rooms().ListMembers(baseCtx, roomID)
			if err != nil {
				e.finishFailed(baseCtx, roomID, &turn, "internal", err.Error(), true)
				return false
			}
			activeMembers := make([]domain.RoomMember, 0, len(members))
			for _, m := range members {
				if m.Active {
					activeMembers = append(activeMembers, m)
				}
			}
			if len(activeMembers) == 0 {
				e.finishFailed(baseCtx, roomID, &turn, "invalid_input", "no active character in room", false)
				return false
			}

			maxTurns := room.MaxTurnsPerInput
			if maxTurns <= 0 {
				maxTurns = defaultGroupMaxTurns
			}

			allMsgs, err := e.rdb.Messages().List(baseCtx, roomID, 0, 500)
			if err != nil {
				e.finishFailed(baseCtx, roomID, &turn, "internal", err.Error(), true)
				return false
			}
			latestUserText := latestUserMessageText(allMsgs)
			snap := e.providers.Snapshot()
			defer snap.Close()

			var member *domain.RoomMember
			resumingActor := cp.ActorID != "" && (len(cp.RemainingCalls) > 0 || len(cp.ToolHistory) > 0)
			if resumingActor {
				for i := range activeMembers {
					if activeMembers[i].CharacterID == cp.ActorID {
						m := activeMembers[i]
						member = &m
						break
					}
				}
			}
			if member == nil {
				if cp.GroupSteps >= maxTurns {
					if err := e.finishCompleted(baseCtx, roomID, &turn, lastUsage); err != nil {
						e.finishFailed(baseCtx, roomID, &turn, "internal", err.Error(), true)
					}
					return false
				}
				if cp.Phase == "group_step_committed" {
					cp.Phase = "group_continue"
					cp.LastActorID = ""
					cp.LastActorName = ""
					cp.LastReply = ""
				}
				chosen, nextGauges := ReserveActor(activeMembers, cp.GroupGauges, cp.GroupWaited, allMsgs)
				if chosen == nil {
					var err error
					if cp.GroupSteps == 0 {
						err = e.finishGroupSilence(baseCtx, roomID, &turn, lastUsage)
					} else {
						err = e.finishCompleted(baseCtx, roomID, &turn, lastUsage)
					}
					if err != nil {
						e.finishFailed(baseCtx, roomID, &turn, "internal", err.Error(), true)
					}
					return false
				}
				member = chosen
				cp.ActorID = chosen.CharacterID
				cp.GroupGauges = nextGauges
				cp.Phase = "group_reserved"
				e.saveCheckpoint(baseCtx, &turn, cp)

				if snap.Gateway == nil {
					e.finishFailed(baseCtx, roomID, &turn, "model_unavailable", "no LLM provider is enabled or initialized", false)
					return false
				}
				models := ResolveModels(baseCtx, snap.Config, room, member.CharacterSnapshot, snap.Gateway)
				var decEval memory.DecisionEvaluator
				if snap.Decisions != nil {
					decEval = snap.Decisions
				}
				if !e.evaluateParticipation(specCtx, decEval, models.DecisionModel, room, *member, activeMembers, cp.GroupWaited, cp.GroupSteps, allMsgs) {
					if interrupted, nextCtx := e.handlePostCancel(baseCtx, roomID, &turn, room, members); interrupted == interceptStop {
						return false
					} else if interrupted == interceptCutIn {
						specCtx = nextCtx
						cp = reloadCheckpoint(turn.CheckpointJSON)
						return true
					}
					cp.GroupWaited = append(cp.GroupWaited, member.CharacterID)
					cp.ActorID = ""
					e.saveCheckpoint(baseCtx, &turn, cp)
					return true
				}
				if interrupted, nextCtx := e.handlePostCancel(baseCtx, roomID, &turn, room, members); interrupted == interceptStop {
					return false
				} else if interrupted == interceptCutIn {
					specCtx = nextCtx
					cp = reloadCheckpoint(turn.CheckpointJSON)
					return true
				}
			}

			res := e.executeActorStep(baseCtx, specCtx, roomID, &turn, &cp, room, members, member, latestUserText, maxTurns)
			switch res.outcome {
			case actorStepPaused, actorStepStopped, actorStepFailed:
				return false
			case actorStepCutIn:
				specCtx = res.nextCtx
				cp = reloadCheckpoint(turn.CheckpointJSON)
				return true
			case actorStepCommitted:
				if res.usage != nil {
					lastUsage = res.usage
				}
				confirmed := fmtGroupConfirmed(room, member.CharacterSnapshot.Name, latestUserText, res.replyText, allMsgs)
				e.schedulePostCommit(room, *member, members, turn.ID, confirmed, res.observedBy, res.models)
				if res.turnCompleted {
					return false
				}

				if interrupted, nextCtx := e.handlePostCancel(baseCtx, roomID, &turn, room, members); interrupted == interceptStop {
					return false
				} else if interrupted == interceptCutIn {
					specCtx = nextCtx
					cp = reloadCheckpoint(turn.CheckpointJSON)
					return true
				}
			}
			return true
		}()
		if !shouldContinue {
			return
		}
	}
}

func reloadCheckpoint(raw string) turnCheckpoint {
	var cp turnCheckpoint
	_ = json.Unmarshal([]byte(raw), &cp)
	return cp
}

func fmtGroupConfirmed(room domain.Room, actorName, latestUserText, replyText string, prior []domain.Message) string {
	var b strings.Builder
	if len(prior) > 0 {
		last := prior[len(prior)-1]
		if last.AuthorName != "" && last.Content != "" {
			b.WriteString(last.AuthorName)
			b.WriteString(": ")
			b.WriteString(last.Content)
			b.WriteByte('\n')
		}
	} else if latestUserText != "" {
		b.WriteString(room.PersonaSnapshot.Name)
		b.WriteString(": ")
		b.WriteString(latestUserText)
		b.WriteByte('\n')
	}
	b.WriteString(actorName)
	b.WriteString(": ")
	b.WriteString(replyText)
	return b.String()
}
