package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"

	"github.com/snowmerak/q/v2/pkg/app/config"
	"github.com/snowmerak/q/v2/pkg/domain"
	llmprovider "github.com/snowmerak/q/v2/pkg/llm"
	"github.com/snowmerak/q/v2/pkg/llm/decisions"
	"github.com/snowmerak/q/v2/pkg/llm/gateway"
	"github.com/snowmerak/q/v2/pkg/memory"
	"github.com/snowmerak/q/v2/pkg/storage"
	"github.com/snowmerak/q/v2/pkg/storage/outbox"
	"github.com/snowmerak/q/v2/pkg/task"
)

var (
	ErrInvalidInput        = errors.New("runtime: invalid input")
	ErrRoomNotFound        = errors.New("runtime: room not found")
	ErrTurnNotFound        = errors.New("runtime: turn not found")
	ErrRoomBusy            = errors.New("runtime: room already has a turn or compaction in progress")
	ErrIdempotencyConflict = errors.New("runtime: request_id already exists with different input")
	ErrTurnNotRetryable    = errors.New("runtime: turn cannot be retried in its current status")
)

// ProviderSnapshot holds a point-in-time view of dynamically hot-reloadable backends.
// Callers must invoke Close when done so retired gateways close cleanly.
type ProviderSnapshot struct {
	Config    config.Config
	Gateway   *gateway.Gateway
	Decisions *decisions.Registry
	Embedder  memory.QueryEmbedder
	Release   func()
}

// Close releases any underlying provider reference held by this snapshot.
func (s ProviderSnapshot) Close() {
	if s.Release != nil {
		s.Release()
	}
}

// ProviderSource provides thread-safe access to the latest ProviderSnapshot.
type ProviderSource interface {
	Snapshot() ProviderSnapshot
}

type SubmitTurnRequest struct {
	RequestID   string `json:"request_id"`
	Text        string `json:"text"`
	LocationTag string `json:"location_tag,omitempty"`
}

type SubmitTurnResult struct {
	Turn             domain.Turn
	UserMessageID    string
	AlreadyCompleted bool
	AlreadyRunning   bool
}

type turnCheckpoint struct {
	UserMessageID       string                 `json:"user_message_id,omitempty"`
	ActorID             string                 `json:"actor_id,omitempty"`
	Phase               string                 `json:"phase,omitempty"`
	ToolHistory         []llmprovider.Message  `json:"tool_history,omitempty"`
	LoadedSkills        []domain.RetainedSkill `json:"loaded_skills,omitempty"`
	PendingInvocationID string                 `json:"pending_invocation_id,omitempty"`
	PendingQuestionID   string                 `json:"pending_question_id,omitempty"`
	PendingToolCallID   string                 `json:"pending_tool_call_id,omitempty"`
	RemainingCalls      []llmprovider.ToolCall `json:"remaining_calls,omitempty"`
	ToolRounds          int                    `json:"tool_rounds,omitempty"`
	Thinking            string                 `json:"thinking,omitempty"`
	GroupGauges         map[string]float64     `json:"group_gauges,omitempty"`
	GroupWaited         []string               `json:"group_waited,omitempty"`
	GroupSteps          int                    `json:"group_steps,omitempty"`
	LastActorID         string                 `json:"last_actor_id,omitempty"`
	LastActorName       string                 `json:"last_actor_name,omitempty"`
	LastReply           string                 `json:"last_reply,omitempty"`
}

// Engine executes direct and group character turns, broadcasts SSE events, and
// schedules post-commit memory extraction and emotional state appraisal.
type Engine struct {
	rdb       storage.RDBStore
	search    storage.SearchIndex
	providers ProviderSource
	logger    *slog.Logger
	hub       *InterceptHub
	events    *EventBus

	bgWG    sync.WaitGroup
	mu      sync.Mutex
	tools   *task.Registry
	dataDir string
	closed  bool
}

func NewEngine(rdb storage.RDBStore, search storage.SearchIndex, providers ProviderSource, logger *slog.Logger) *Engine {
	if logger == nil {
		logger = slog.Default()
	}
	return &Engine{
		rdb:       rdb,
		search:    search,
		providers: providers,
		logger:    logger,
		hub:       NewInterceptHub(),
		events:    NewEventBus(),
	}
}

func (e *Engine) Events() *EventBus  { return e.events }
func (e *Engine) Hub() *InterceptHub { return e.hub }

type CompactMemberResult struct {
	CharacterID         string `json:"character_id"`
	CharacterName       string `json:"character_name"`
	Compacted           bool   `json:"compacted"`
	CompactedThroughSeq int64  `json:"compacted_through_seq"`
	Error               string `json:"error,omitempty"`
}

// CompactRoom manually compacts each selected active member's visible history.
func (e *Engine) CompactRoom(ctx context.Context, roomID, characterID string) ([]CompactMemberResult, error) {
	room, err := e.rdb.Rooms().Get(ctx, roomID)
	if errors.Is(err, storage.ErrNotFound) {
		return nil, ErrRoomNotFound
	}
	if err != nil {
		return nil, err
	}
	members, err := e.rdb.Rooms().ListMembers(ctx, roomID)
	if err != nil {
		return nil, err
	}
	characterID = strings.TrimSpace(characterID)
	members = slices.DeleteFunc(members, func(m domain.RoomMember) bool {
		return !m.Active || (characterID != "" && m.CharacterID != characterID)
	})
	if characterID != "" && len(members) == 0 {
		return nil, fmt.Errorf("%w: character %q is not an active room member", ErrInvalidInput, characterID)
	}
	if !e.hub.StartCompaction(roomID) {
		return nil, ErrRoomBusy
	}
	defer e.hub.FinishCompaction(roomID)
	results := make([]CompactMemberResult, 0, len(members))
	if len(members) == 0 {
		return results, nil
	}
	allMsgs, err := e.rdb.Messages().List(ctx, roomID, 0, 500)
	if err != nil {
		return nil, err
	}
	snap := e.providers.Snapshot()
	defer snap.Close()
	var lookup memory.ModelLookup
	if snap.Gateway != nil {
		lookup = snap.Gateway
	}
	for _, member := range members {
		models := ResolveModels(ctx, snap.Config, room, member.CharacterSnapshot, lookup)
		var chat memory.ChatCompleter
		if snap.Gateway != nil {
			chat = NewUsageChat(snap.Gateway, e.rdb, roomID, "", member.CharacterID, "compact")
		}
		cur, compacted, err := CompactMemberNow(ctx, e.rdb, chat, room, member, allMsgs, models)
		res := CompactMemberResult{
			CharacterID: cur.CharacterID, CharacterName: cur.CharacterSnapshot.Name,
			Compacted: compacted, CompactedThroughSeq: cur.ActorState.CompactedThroughSeq,
		}
		if err != nil {
			res.Error = err.Error()
		}
		if compacted {
			e.events.Publish(roomID, "room.compacted", map[string]any{
				"character_id": res.CharacterID, "compacted_through_seq": res.CompactedThroughSeq, "manual": true,
			})
		}
		results = append(results, res)
	}
	return results, nil
}

// Close stops all active turns and waits for in-flight turn & background goroutines.
func (e *Engine) Close() {
	if e == nil {
		return
	}
	e.mu.Lock()
	e.closed = true
	e.mu.Unlock()

	e.hub.StopAll()
	e.bgWG.Wait()
}

// SubmitTurn validates input, checks (room_id, request_id) idempotency, commits the
// user message, and launches asynchronous character execution for the turn.
func (e *Engine) SubmitTurn(ctx context.Context, roomID string, req SubmitTurnRequest) (SubmitTurnResult, error) {
	req.RequestID = strings.TrimSpace(req.RequestID)
	req.Text = strings.TrimSpace(req.Text)
	req.LocationTag = strings.TrimSpace(req.LocationTag)
	if req.RequestID == "" || req.Text == "" {
		return SubmitTurnResult{}, fmt.Errorf("%w: request_id and text are required", ErrInvalidInput)
	}

	e.mu.Lock()
	closed := e.closed
	e.mu.Unlock()
	if closed {
		return SubmitTurnResult{}, errors.New("runtime: engine is closed")
	}

	room, err := e.rdb.Rooms().Get(ctx, roomID)
	if err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			return SubmitTurnResult{}, ErrRoomNotFound
		}
		return SubmitTurnResult{}, err
	}
	if room.Mode != domain.RoomModeDirect && room.Mode != domain.RoomModeGroup {
		return SubmitTurnResult{}, fmt.Errorf("%w: unsupported room mode %q", ErrInvalidInput, room.Mode)
	}
	members, err := e.rdb.Rooms().ListMembers(ctx, roomID)
	if err != nil {
		return SubmitTurnResult{}, err
	}
	var activeMember *domain.RoomMember
	for i := range members {
		if members[i].Active {
			activeMember = &members[i]
			break
		}
	}
	if activeMember == nil {
		return SubmitTurnResult{}, fmt.Errorf("%w: room has no active character", ErrInvalidInput)
	}

	inputHash := domain.HashInput(req.Text + "\x00" + req.LocationTag)

	var (
		turn          domain.Turn
		created       bool
		userMessageID string
		specCtx       context.Context
		acquiredSlot  bool
	)

	// Serialize room slot checks safely without holding lock during LLM calls.
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return SubmitTurnResult{}, errors.New("runtime: engine is closed")
	}
	err = e.rdb.Tx(ctx, func(tx storage.RDBTx) error {
		latest, err := tx.Turns().ListByRoom(ctx, roomID, 1)
		if err != nil {
			return err
		}
		createdAt := domain.NowMS()
		if len(latest) > 0 {
			// Keep the newest turn first even when turns share a wall-clock millisecond.
			createdAt = max(createdAt, latest[0].CreatedAt+1)
		}
		t, wasCreated, err := tx.Turns().CreateOrGetIdempotent(ctx, domain.Turn{
			RoomID:    roomID,
			RequestID: req.RequestID,
			InputHash: inputHash,
			Status:    domain.TurnStatusRunning,
			CreatedAt: createdAt,
		})
		if err != nil {
			if errors.Is(err, storage.ErrConflict) {
				return ErrIdempotencyConflict
			}
			return err
		}
		turn = t
		created = wasCreated

		if !wasCreated {
			var cp turnCheckpoint
			_ = json.Unmarshal([]byte(t.CheckpointJSON), &cp)
			userMessageID = cp.UserMessageID
			switch t.Status {
			case domain.TurnStatusCompleted, domain.TurnStatusAwaitingApproval, domain.TurnStatusAwaitingUser:
				return nil
			case domain.TurnStatusRunning:
				if e.hub.IsTurnActive(roomID, t.ID) {
					return nil
				}
				if err := ensureLatestTurnTx(ctx, tx, roomID, turn.ID, ErrTurnNotRetryable); err != nil {
					return err
				}
				if err := e.fenceInterruptedToolsTx(ctx, tx, &turn); err != nil {
					return err
				}
				sc, ok := e.hub.StartTurn(roomID, t.ID)
				if !ok {
					return ErrRoomBusy
				}
				specCtx = sc
				acquiredSlot = true
				turn.Status = domain.TurnStatusRunning
				turn.ErrorCode = ""
				turn.ErrorMessage = ""
				turn.CompletedAt = nil
				return tx.Turns().Update(ctx, turn)
			default:
				if err := ensureLatestTurnTx(ctx, tx, roomID, turn.ID, ErrTurnNotRetryable); err != nil {
					return err
				}
				sc, ok := e.hub.StartTurn(roomID, t.ID)
				if !ok {
					return ErrRoomBusy
				}
				specCtx = sc
				acquiredSlot = true
				turn.Status = domain.TurnStatusRunning
				turn.ErrorCode = ""
				turn.ErrorMessage = ""
				turn.CompletedAt = nil
				return tx.Turns().Update(ctx, turn)
			}
		}

		// New turn requires exclusive room turn slot.
		sc, ok := e.hub.StartTurn(roomID, turn.ID)
		if !ok {
			return ErrRoomBusy
		}
		specCtx = sc
		acquiredSlot = true

		openTurns, err := tx.Turns().ListOpenByRoom(ctx, roomID)
		if err != nil {
			return err
		}
		for _, openTurn := range openTurns {
			if isWaitingTurn(openTurn) {
				if err := cancelSupersededTurnTx(ctx, tx, openTurn); err != nil {
					return err
				}
			}
		}

		observedBy := make([]string, 0, len(members)+1)
		if room.PersonaID != "" {
			observedBy = append(observedBy, room.PersonaID)
		}
		for _, m := range members {
			if m.Active {
				observedBy = append(observedBy, m.CharacterID)
			}
		}

		userMsg, err := e.commitMessageTx(ctx, tx, roomID, turn.ID, domain.MessageRoleUser, room.PersonaID, room.PersonaSnapshot.Name, req.Text, req.LocationTag, observedBy)
		if err != nil {
			return err
		}
		userMessageID = userMsg.ID
		actorID := ""
		if room.Mode == domain.RoomModeDirect {
			actorID = activeMember.CharacterID
		}
		cpBytes, _ := json.Marshal(turnCheckpoint{
			UserMessageID: userMessageID,
			ActorID:       actorID,
			Phase:         "submitted",
		})
		turn.CheckpointJSON = string(cpBytes)
		return tx.Turns().Update(ctx, turn)
	})
	e.mu.Unlock()

	if err != nil {
		if acquiredSlot {
			e.hub.FinishTurn(roomID, turn.ID)
		}
		return SubmitTurnResult{}, err
	}

	if !created && !acquiredSlot {
		switch turn.Status {
		case domain.TurnStatusCompleted:
			return SubmitTurnResult{
				Turn:             turn,
				UserMessageID:    userMessageID,
				AlreadyCompleted: true,
			}, nil
		case domain.TurnStatusRunning:
			return SubmitTurnResult{
				Turn:           turn,
				UserMessageID:  userMessageID,
				AlreadyRunning: true,
			}, nil
		case domain.TurnStatusAwaitingApproval, domain.TurnStatusAwaitingUser:
			return SubmitTurnResult{
				Turn:          turn,
				UserMessageID: userMessageID,
			}, nil
		}
	}

	if created || acquiredSlot {
		e.events.Publish(roomID, "turn.started", map[string]any{
			"turn_id":         turn.ID,
			"request_id":      turn.RequestID,
			"user_message_id": userMessageID,
		})
	}
	e.launchTurn(roomID, turn, specCtx)

	return SubmitTurnResult{
		Turn:          turn,
		UserMessageID: userMessageID,
	}, nil
}

// RecoverOrphanTurns fences interrupted tool calls and closes waiting turns
// that older versions left open after a newer turn was created.
func (e *Engine) RecoverOrphanTurns(ctx context.Context) error {
	if e == nil || e.rdb == nil {
		return nil
	}
	rooms, err := e.rdb.Rooms().List(ctx)
	if err != nil {
		return err
	}
	for _, rm := range rooms {
		turns, err := e.rdb.Turns().ListOpenByRoom(ctx, rm.ID)
		if err != nil {
			return err
		}
		if len(turns) == 0 {
			continue
		}
		latest, err := e.rdb.Turns().ListByRoom(ctx, rm.ID, 1)
		if err != nil {
			return err
		}
		if len(latest) == 0 {
			continue
		}
		for _, t := range turns {
			if isWaitingTurn(t) && t.ID != latest[0].ID {
				if err := e.rdb.Tx(ctx, func(tx storage.RDBTx) error {
					return cancelSupersededTurnTx(ctx, tx, t)
				}); err != nil {
					return err
				}
				continue
			}
			if t.Status != domain.TurnStatusRunning || e.hub.IsTurnActive(rm.ID, t.ID) {
				continue
			}
			turn := t
			if err := e.rdb.Tx(ctx, func(tx storage.RDBTx) error {
				if err := e.fenceInterruptedToolsTx(ctx, tx, &turn); err != nil {
					return err
				}
				now := domain.NowMS()
				turn.Status = domain.TurnStatusFailed
				turn.ErrorCode = "interrupted"
				turn.ErrorMessage = "turn interrupted by process restart; retry to resume from checkpoint"
				turn.CompletedAt = &now
				return tx.Turns().Update(ctx, turn)
			}); err != nil {
				return err
			}
		}
	}
	return nil
}

func isWaitingTurn(turn domain.Turn) bool {
	return turn.Status == domain.TurnStatusAwaitingApproval || turn.Status == domain.TurnStatusAwaitingUser
}

func cancelSupersededTurnTx(ctx context.Context, tx storage.RDBTx, turn domain.Turn) error {
	const reason = "a newer turn was started in this room"
	tools := tx.Tools()
	invocations, err := tools.ListInvocationsByTurn(ctx, turn.ID)
	if err != nil {
		return err
	}
	for _, inv := range invocations {
		// While a turn is paused, ask_to_user may still be marked running.
		if inv.Status == domain.ToolStatusPendingApproval || inv.Status == domain.ToolStatusRunning {
			inv.Status = domain.ToolStatusCancelled
			inv.ErrorMessage = reason
			if err := tools.UpdateInvocation(ctx, inv); err != nil {
				return err
			}
		}
	}
	questions, err := tools.ListQuestionsByTurn(ctx, turn.ID)
	if err != nil {
		return err
	}
	for _, q := range questions {
		if q.Status == domain.QuestionStatusPending {
			q.Status = domain.QuestionStatusCancelled
			if err := tools.UpdateQuestion(ctx, q); err != nil {
				return err
			}
		}
	}
	now := domain.NowMS()
	turn.Status = domain.TurnStatusCancelled
	turn.ErrorCode = "superseded"
	turn.ErrorMessage = reason
	turn.CompletedAt = &now
	return tx.Turns().Update(ctx, turn)
}

func (e *Engine) fenceInterruptedToolsTx(ctx context.Context, tx storage.RDBTx, turn *domain.Turn) error {
	invs, err := tx.Tools().ListInvocationsByTurn(ctx, turn.ID)
	if err != nil {
		return err
	}
	var cp turnCheckpoint
	_ = json.Unmarshal([]byte(turn.CheckpointJSON), &cp)
	changed := false
	for _, inv := range invs {
		if inv.Status != domain.ToolStatusRunning {
			continue
		}
		changed = true
		inv.Status = domain.ToolStatusFailed
		inv.ErrorMessage = "interrupted by process restart; external outcome unknown"
		inv.ResultSummary = inv.ErrorMessage
		inv.UpdatedAt = domain.NowMS()
		if err := tx.Tools().UpdateInvocation(ctx, inv); err != nil {
			return err
		}
		if inv.CallID != "" {
			cp.RemainingCalls = dropToolCallByID(cp.RemainingCalls, inv.CallID)
			cp.ToolHistory = append(cp.ToolHistory, llmprovider.Message{
				Role:       llmprovider.RoleTool,
				ToolCallID: inv.CallID,
				Content:    "Tool execution was interrupted by a server restart; external side effects are unknown. Verify state before retrying.",
			})
		}
		if cp.PendingInvocationID == inv.ID {
			cp.PendingInvocationID = ""
		}
	}
	if changed {
		cp.Phase = "interrupted"
		cpBytes, _ := json.Marshal(cp)
		turn.CheckpointJSON = string(cpBytes)
	}
	return nil
}

func ensureLatestTurnTx(ctx context.Context, tx storage.RDBTx, roomID, turnID string, sentinel error) error {
	latest, err := tx.Turns().ListByRoom(ctx, roomID, 1)
	if err != nil {
		return err
	}
	if len(latest) > 0 && latest[0].ID != turnID {
		return fmt.Errorf("%w: only the latest turn in a room can be resumed", sentinel)
	}
	return nil
}

// RetryTurn resumes the room's latest turn from its saved checkpoint if the turn
// failed, was cancelled, or is still running after being orphaned.
func (e *Engine) RetryTurn(ctx context.Context, roomID, turnID string) (domain.Turn, error) {
	if _, err := e.rdb.Rooms().Get(ctx, roomID); err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			return domain.Turn{}, ErrRoomNotFound
		}
		return domain.Turn{}, err
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return domain.Turn{}, errors.New("runtime: engine is closed")
	}

	turn, err := e.rdb.Turns().Get(ctx, turnID)
	if err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			return domain.Turn{}, ErrTurnNotFound
		}
		return domain.Turn{}, err
	}
	if turn.RoomID != roomID {
		return domain.Turn{}, ErrTurnNotFound
	}
	isOrphanRunning := turn.Status == domain.TurnStatusRunning && !e.hub.IsTurnActive(roomID, turn.ID)
	if turn.Status != domain.TurnStatusFailed && turn.Status != domain.TurnStatusCancelled && !isOrphanRunning {
		return domain.Turn{}, fmt.Errorf("%w: status is %s", ErrTurnNotRetryable, turn.Status)
	}

	specCtx, ok := e.hub.StartTurn(roomID, turn.ID)
	if !ok {
		return domain.Turn{}, ErrRoomBusy
	}

	err = e.rdb.Tx(ctx, func(tx storage.RDBTx) error {
		if err := ensureLatestTurnTx(ctx, tx, roomID, turn.ID, ErrTurnNotRetryable); err != nil {
			return err
		}
		if isOrphanRunning {
			if err := e.fenceInterruptedToolsTx(ctx, tx, &turn); err != nil {
				return err
			}
		}
		turn.Status = domain.TurnStatusRunning
		turn.ErrorCode = ""
		turn.ErrorMessage = ""
		turn.CompletedAt = nil
		return tx.Turns().Update(ctx, turn)
	})
	if err != nil {
		e.hub.FinishTurn(roomID, turn.ID)
		return domain.Turn{}, err
	}

	var cp turnCheckpoint
	_ = json.Unmarshal([]byte(turn.CheckpointJSON), &cp)
	e.events.Publish(roomID, "turn.started", map[string]any{
		"turn_id":         turn.ID,
		"request_id":      turn.RequestID,
		"user_message_id": cp.UserMessageID,
	})
	e.launchTurn(roomID, turn, specCtx)
	return turn, nil
}

// Intercept triggers an immediate cut-in (non-empty text) or stop (empty text)
// on any active turn in roomID.
func (e *Engine) Intercept(roomID, text string) bool {
	turnID, kind, accepted := e.hub.Intercept(roomID, text)
	if !accepted {
		return false
	}
	payload := map[string]any{
		"turn_id": turnID,
		"kind":    kind,
	}
	if kind == "cut_in" {
		payload["text"] = strings.TrimSpace(text)
	}
	e.events.Publish(roomID, "turn.intercepted", payload)
	return true
}

type actorStepOutcome int

const (
	actorStepCommitted actorStepOutcome = iota
	actorStepPaused
	actorStepStopped
	actorStepCutIn
	actorStepFailed
)

type actorStepResult struct {
	outcome       actorStepOutcome
	nextCtx       context.Context
	replyText     string
	message       domain.Message
	observedBy    []string
	usage         *llmprovider.Usage
	models        ResolvedModels
	turnCompleted bool
}

func latestUserMessageText(allMsgs []domain.Message) string {
	for i := len(allMsgs) - 1; i >= 0; i-- {
		if allMsgs[i].Role == domain.MessageRoleUser {
			return allMsgs[i].Content
		}
	}
	return ""
}

func (e *Engine) launchTurn(roomID string, turn domain.Turn, specCtx context.Context) {
	e.bgWG.Add(1)
	go func() {
		defer e.bgWG.Done()
		defer e.hub.FinishTurn(roomID, turn.ID)
		room, err := e.rdb.Rooms().Get(context.Background(), roomID)
		if err == nil && room.Mode == domain.RoomModeGroup {
			e.executeGroupTurn(roomID, turn, specCtx)
			return
		}
		e.executeDirectTurn(roomID, turn, specCtx)
	}()
}

func (e *Engine) executeDirectTurn(roomID string, turn domain.Turn, specCtx context.Context) {
	baseCtx := context.Background()
	var cp turnCheckpoint
	_ = json.Unmarshal([]byte(turn.CheckpointJSON), &cp)

	for {
		if e.hub.IsStopped(roomID, turn.ID) {
			e.finishCancelled(baseCtx, roomID, &turn)
			return
		}

		room, err := e.rdb.Rooms().Get(baseCtx, roomID)
		if err != nil {
			e.finishFailed(baseCtx, roomID, &turn, "internal", err.Error(), false)
			return
		}
		members, err := e.rdb.Rooms().ListMembers(baseCtx, roomID)
		if err != nil {
			e.finishFailed(baseCtx, roomID, &turn, "internal", err.Error(), true)
			return
		}
		var member *domain.RoomMember
		for i := range members {
			if members[i].Active {
				member = &members[i]
				break
			}
		}
		if member == nil {
			e.finishFailed(baseCtx, roomID, &turn, "invalid_input", "no active character in room", false)
			return
		}
		allMsgs, err := e.rdb.Messages().List(baseCtx, roomID, 0, 500)
		if err != nil {
			e.finishFailed(baseCtx, roomID, &turn, "internal", err.Error(), true)
			return
		}
		latestUserText := latestUserMessageText(allMsgs)

		res := e.executeActorStep(baseCtx, specCtx, roomID, &turn, &cp, room, members, member, latestUserText, 0)
		switch res.outcome {
		case actorStepPaused, actorStepStopped, actorStepFailed:
			return
		case actorStepCutIn:
			specCtx = res.nextCtx
			cp = reloadCheckpoint(turn.CheckpointJSON)
			continue
		case actorStepCommitted:
			confirmed := fmt.Sprintf("%s: %s\n%s: %s", room.PersonaSnapshot.Name, latestUserText, member.CharacterSnapshot.Name, res.replyText)
			e.schedulePostCommit(room, *member, members, turn.ID, confirmed, res.observedBy, res.models)
			return
		}
	}
}

func (e *Engine) executeActorStep(
	baseCtx context.Context,
	specCtx context.Context,
	roomID string,
	turn *domain.Turn,
	cp *turnCheckpoint,
	room domain.Room,
	members []domain.RoomMember,
	member *domain.RoomMember,
	latestUserText string,
	groupMaxTurns int,
) actorStepResult {
	for {
		res, keepGoing := func() (actorStepResult, bool) {
			if e.hub.IsStopped(roomID, turn.ID) {
				e.finishCancelled(baseCtx, roomID, turn)
				return actorStepResult{outcome: actorStepStopped}, false
			}

			snap := e.providers.Snapshot()
			defer snap.Close()
			if snap.Gateway == nil {
				e.finishFailed(baseCtx, roomID, turn, "model_unavailable", "no LLM provider is enabled or initialized", false)
				return actorStepResult{outcome: actorStepFailed}, false
			}
			models := ResolveModels(baseCtx, snap.Config, room, member.CharacterSnapshot, snap.Gateway)
			if models.ChatModel == "" {
				e.finishFailed(baseCtx, roomID, turn, "model_unavailable", "no chat model configured for character, room, or defaults", false)
				return actorStepResult{outcome: actorStepFailed}, false
			}
			modelMeta, err := snap.Gateway.Model(baseCtx, models.ChatModel)
			if err != nil {
				e.finishFailed(baseCtx, roomID, turn, "model_unavailable", fmt.Sprintf("configured chat model %q is unavailable: %v", models.ChatModel, err), false)
				return actorStepResult{outcome: actorStepFailed}, false
			}

			allMsgs, err := e.rdb.Messages().List(baseCtx, roomID, 0, 500)
			if err != nil {
				e.finishFailed(baseCtx, roomID, turn, "internal", err.Error(), true)
				return actorStepResult{outcome: actorStepFailed}, false
			}
			latestUserText = latestUserMessageText(allMsgs)

			toolReg, dataDir := e.currentTools()

			// Step 0: Resume any pending approved/rejected/answered tool calls before starting a new LLM step.
			if len(cp.RemainingCalls) > 0 && toolReg != nil {
				outcome, nextCtx := e.processToolCalls(baseCtx, specCtx, roomID, turn, cp, room, members, *member, snap, models, latestUserText, toolReg, dataDir)
				switch outcome {
				case toolLoopPaused:
					return actorStepResult{outcome: actorStepPaused}, false
				case toolLoopStopped:
					return actorStepResult{outcome: actorStepStopped}, false
				case toolLoopFailed:
					return actorStepResult{outcome: actorStepFailed}, false
				case toolLoopCutIn:
					return actorStepResult{outcome: actorStepCutIn, nextCtx: nextCtx}, false
				}
			}

			// Step 1: Memory Recall (skip redundant recall inside multi-step tool loop).
			var recalled []memory.RecalledItem
			if len(cp.ToolHistory) == 0 {
				HydrateMemberCharacterValues(baseCtx, e.rdb, member)
				e.events.Publish(roomID, "actor.status", map[string]any{
					"turn_id":    turn.ID,
					"actor_id":   member.CharacterID,
					"actor_name": member.CharacterSnapshot.Name,
					"phase":      "recalling",
				})

				recentExcerpts, excludeIDs := buildRecentExcerpts(allMsgs, member.CharacterID, 8)
				if pc := member.ActorState.PromptCache; pc != nil && pc.EpochSeq == member.ActorState.CompactedThroughSeq {
					for _, id := range pc.RecalledIDs {
						excludeIDs[id] = struct{}{}
					}
				}
				var decEval memory.DecisionEvaluator
				if snap.Decisions != nil {
					decEval = snap.Decisions
				}
				memDeps := memory.Deps{
					Chat:      NewUsageChat(snap.Gateway, e.rdb, roomID, turn.ID, member.CharacterID, "recall"),
					Models:    snap.Gateway,
					Decisions: decEval,
					Embedder:  snap.Embedder,
				}
				var skillHints []memory.RecalledItem
				var recallWG sync.WaitGroup
				recallWG.Add(1)
				go func() {
					defer recallWG.Done()
					recalled, _ = memory.Recall(specCtx, e.rdb, e.search, memDeps, memory.RecallInput{
						RoomID:             roomID,
						ActorID:            member.CharacterID,
						ActorName:          member.CharacterSnapshot.Name,
						UserName:           room.PersonaSnapshot.Name,
						CurrentText:        latestUserText,
						Recent:             recentExcerpts,
						ExcludeIDs:         excludeIDs,
						DecisionModel:      models.DecisionModel,
						RecallPlannerModel: models.RecallPlannerModel,
						OwnBudget:          models.ContextWindow,
						NowMS:              domain.NowMS(),
					})
				}()
				if toolReg != nil && toolReg.Skills() != nil {
					recallWG.Add(1)
					go func() {
						defer recallWG.Done()
						skillDeps := memDeps
						skillDeps.Chat = NewUsageChat(snap.Gateway, e.rdb, roomID, turn.ID, member.CharacterID, "skill_recall")
						skillHints = recallRelevantSkills(specCtx, toolReg.Skills(), skillDeps, SkillRecallInput{
							ActorName:          member.CharacterSnapshot.Name,
							UserName:           room.PersonaSnapshot.Name,
							WorkDir:            room.WorkDir,
							CurrentText:        latestUserText,
							Recent:             recentExcerpts,
							DecisionModel:      models.DecisionModel,
							RecallPlannerModel: models.RecallPlannerModel,
						})
					}()
				}
				recallWG.Wait()
				if len(skillHints) > 0 {
					recalled = append(recalled, skillHints...)
				}

				if interrupted, nextCtx := e.handlePostCancel(baseCtx, roomID, turn, room, members); interrupted == interceptStop {
					return actorStepResult{outcome: actorStepStopped}, false
				} else if interrupted == interceptCutIn {
					return actorStepResult{outcome: actorStepCutIn, nextCtx: nextCtx}, false
				}

				// Step 2: 85% budget compaction if needed
				compactChat := NewUsageChat(snap.Gateway, e.rdb, roomID, turn.ID, member.CharacterID, "compact")
				updatedMember, compacted, compErr := CompactIfNeeded(specCtx, e.rdb, compactChat, room, *member, recalled, allMsgs, models, turn.ID)
				if compErr == nil {
					*member = updatedMember
				}
				if compErr == nil && compacted {
					e.events.Publish(roomID, "room.compacted", map[string]any{
						"turn_id":               turn.ID,
						"character_id":          updatedMember.CharacterID,
						"compacted_through_seq": updatedMember.ActorState.CompactedThroughSeq,
					})
				}
				if prepMember, prepErr := PrepareAppendOnlyContext(baseCtx, e.rdb, room, *member, recalled, allMsgs); prepErr == nil {
					*member = prepMember
				}
				if interrupted, nextCtx := e.handlePostCancel(baseCtx, roomID, turn, room, members); interrupted == interceptStop {
					return actorStepResult{outcome: actorStepStopped}, false
				} else if interrupted == interceptCutIn {
					return actorStepResult{outcome: actorStepCutIn, nextCtx: nextCtx}, false
				}
			}

			// Step 3: Build Actor Prompt (+ accumulated ToolHistory for this turn)
			prompt, err := BuildActorPrompt(room, *member, recalled, allMsgs, models.ContextWindow)
			if err != nil {
				code := "internal"
				if errors.Is(err, memory.ErrValuesTooLarge) {
					code = "values_too_large"
				}
				e.finishFailed(baseCtx, roomID, turn, code, err.Error(), false)
				return actorStepResult{outcome: actorStepFailed}, false
			}
			reqMessages := make([]llmprovider.Message, 0, len(prompt.Messages)+len(cp.ToolHistory))
			reqMessages = append(reqMessages, prompt.Messages...)
			reqMessages = append(reqMessages, cp.ToolHistory...)

			var toolDefs []llmprovider.Tool
			if toolReg != nil && (modelMeta.Capabilities == nil || modelMeta.Capabilities.ToolCalling == nil || *modelMeta.Capabilities.ToolCalling) {
				if access, err := e.currentToolAccess(specCtx, member.CharacterID); err == nil {
					toolDefs = slices.DeleteFunc(toolReg.ToolDefinitions(), func(tool llmprovider.Tool) bool {
						return !access.Allows(tool.Function.Name)
					})
				}
			}

			// Step 4: Stream response
			e.events.Publish(roomID, "actor.status", map[string]any{
				"turn_id":    turn.ID,
				"actor_id":   member.CharacterID,
				"actor_name": member.CharacterSnapshot.Name,
				"phase":      "thinking",
			})

			effectiveApprovalMode := task.EffectiveMode(snap.Config.Tools.ApprovalMode, room.ApprovalModeOverride, member.CharacterSnapshot.ApprovalPolicyOverride, nil, "")
			stream, err := snap.Gateway.ChatStream(specCtx, llmprovider.ChatRequest{
				Model:               models.ChatModel,
				Messages:            reqMessages,
				Tools:               toolDefs,
				ConversationID:      fmt.Sprintf("cache_%s_%s_%d", room.ID, member.CharacterID, member.ActorState.CompactedThroughSeq),
				ReasoningEffort:     models.ReasoningEffort,
				WorkingDirectory:    room.WorkDir,
				ACPMode:             models.ACPMode,
				ACPPermissionPolicy: string(effectiveApprovalMode),
			})
			if err != nil {
				if interrupted, nextCtx := e.handlePostCancel(baseCtx, roomID, turn, room, members); interrupted == interceptStop {
					return actorStepResult{outcome: actorStepStopped}, false
				} else if interrupted == interceptCutIn {
					return actorStepResult{outcome: actorStepCutIn, nextCtx: nextCtx}, false
				}
				e.finishFailed(baseCtx, roomID, turn, "provider_error", err.Error(), true)
				return actorStepResult{outcome: actorStepFailed}, false
			}

			messageID := domain.NewID()
			var buf strings.Builder
			var roundThinking strings.Builder
			thinkParser := newThinkStreamParser()
			toolCallAcc := make(map[int]*llmprovider.ToolCall)
			var streamErr error
			var lastUsage *llmprovider.Usage
			usageModel := models.ChatModel
			publishThinkingDelta := func(delta, promotedFrom string) {
				if delta == "" {
					return
				}
				payload := map[string]any{
					"turn_id":    turn.ID,
					"message_id": messageID,
					"actor_id":   member.CharacterID,
					"actor_name": member.CharacterSnapshot.Name,
					"delta":      delta,
				}
				if promotedFrom != "" {
					payload["promoted_from_message_id"] = promotedFrom
				}
				e.events.Publish(roomID, "thinking.delta", payload)
			}
			for {
				chunk, recvErr := stream.Recv()
				if errors.Is(recvErr, io.EOF) {
					break
				}
				if recvErr != nil {
					streamErr = recvErr
					break
				}
				if chunk == nil {
					continue
				}
				if chunk.Model != "" {
					usageModel = chunk.Model
				}
				if chunk.Usage != nil {
					u := *chunk.Usage
					lastUsage = &u
				}
				if len(chunk.Choices) == 0 {
					continue
				}
				ch := chunk.Choices[0]
				rawText := ""
				rawReasoning := ""
				if ch.Delta != nil {
					rawText = ch.Delta.TextContent()
					rawReasoning = ch.Delta.Reasoning
					if len(ch.Delta.ToolCalls) > 0 {
						accumulateToolCallChunk(toolCallAcc, ch.Delta.ToolCalls)
					}
				} else {
					rawText = ch.Message.TextContent()
					rawReasoning = ch.Message.Reasoning
					if len(ch.Message.ToolCalls) > 0 {
						accumulateToolCallChunk(toolCallAcc, ch.Message.ToolCalls)
					}
				}
				if ch.Phase == "commentary" && rawText != "" {
					rawReasoning += rawText
					rawText = ""
				}
				visDelta, inlineThinkDelta := thinkParser.Feed(rawText)
				thinkDelta := rawReasoning + inlineThinkDelta
				if thinkDelta != "" {
					roundThinking.WriteString(thinkDelta)
					publishThinkingDelta(thinkDelta, "")
				}
				if visDelta != "" {
					buf.WriteString(visDelta)
					e.events.Publish(roomID, "bubble.delta", map[string]any{
						"turn_id":    turn.ID,
						"message_id": messageID,
						"actor_id":   member.CharacterID,
						"delta":      visDelta,
					})
				}
			}
			_ = stream.Close()
			if lastUsage != nil {
				RecordUsage(baseCtx, e.rdb, roomID, turn.ID, member.CharacterID, "chat", usageModel, *lastUsage)
			}

			// Check intercept first before treating context cancellation as provider error.
			if interrupted, nextCtx := e.handlePostCancel(baseCtx, roomID, turn, room, members); interrupted == interceptStop {
				return actorStepResult{outcome: actorStepStopped}, false
			} else if interrupted == interceptCutIn {
				return actorStepResult{outcome: actorStepCutIn, nextCtx: nextCtx}, false
			}
			if streamErr != nil {
				e.finishFailed(baseCtx, roomID, turn, "provider_error", streamErr.Error(), true)
				return actorStepResult{outcome: actorStepFailed}, false
			}

			visTail, thinkTail := thinkParser.Flush()
			if thinkTail != "" {
				roundThinking.WriteString(thinkTail)
				publishThinkingDelta(thinkTail, "")
			}
			if visTail != "" {
				buf.WriteString(visTail)
				e.events.Publish(roomID, "bubble.delta", map[string]any{
					"turn_id":    turn.ID,
					"message_id": messageID,
					"actor_id":   member.CharacterID,
					"delta":      visTail,
				})
			}
			cp.Thinking = appendThinkingBlock(cp.Thinking, roundThinking.String())

			toolCalls := finalizeToolCalls(toolCallAcc)
			if len(toolCalls) > 0 && toolReg != nil {
				maxRounds := snap.Config.Tools.MaxToolRounds
				if maxRounds <= 0 {
					maxRounds = defaultMaxToolRounds
				}
				if cp.ToolRounds >= maxRounds {
					e.finishFailed(baseCtx, roomID, turn, "provider_error", fmt.Sprintf("exceeded max tool rounds (%d)", maxRounds), false)
					return actorStepResult{outcome: actorStepFailed}, false
				}
				if intermediate := strings.TrimSpace(buf.String()); intermediate != "" {
					cp.Thinking = appendThinkingBlock(cp.Thinking, intermediate)
					publishThinkingDelta(intermediate, messageID)
				}
				cp.ToolHistory = append(cp.ToolHistory, llmprovider.Message{
					Role:      llmprovider.RoleAssistant,
					Content:   buf.String(),
					ToolCalls: toolCalls,
				})
				cp.RemainingCalls = toolCalls
				cp.ToolRounds++
				cp.Phase = "tool_loop"
				cpBytes, _ := json.Marshal(cp)
				turn.CheckpointJSON = string(cpBytes)
				_ = e.rdb.Turns().Update(baseCtx, *turn)

				outcome, nextCtx := e.processToolCalls(baseCtx, specCtx, roomID, turn, cp, room, members, *member, snap, models, latestUserText, toolReg, dataDir)
				switch outcome {
				case toolLoopPaused:
					return actorStepResult{outcome: actorStepPaused}, false
				case toolLoopStopped:
					return actorStepResult{outcome: actorStepStopped}, false
				case toolLoopFailed:
					return actorStepResult{outcome: actorStepFailed}, false
				case toolLoopCutIn:
					return actorStepResult{outcome: actorStepCutIn, nextCtx: nextCtx}, false
				default:
					return actorStepResult{}, true
				}
			}

			replyText := strings.TrimSpace(buf.String())
			if replyText == "" {
				e.finishFailed(baseCtx, roomID, turn, "provider_error", "model returned an empty response", true)
				return actorStepResult{outcome: actorStepFailed}, false
			}

			// Step 5: Atomic RDB commit of bubble + outbox (+ turn completion when completeTurn).
			observedBy := make([]string, 0, len(members)+1)
			if room.PersonaID != "" {
				observedBy = append(observedBy, room.PersonaID)
			}
			for _, m := range members {
				if m.Active {
					observedBy = append(observedBy, m.CharacterID)
				}
			}

			meta := make(map[string]any, 2)
			if lastUsage != nil {
				meta["usage"] = lastUsage
			}
			if trimmedThink := strings.TrimSpace(cp.Thinking); trimmedThink != "" {
				meta["thinking"] = trimmedThink
			}
			metaJSON := ""
			if len(meta) > 0 {
				if b, err := json.Marshal(meta); err == nil {
					metaJSON = string(b)
				}
			}

			var committedMsg domain.Message
			var retainedSkills []domain.RetainedSkill
			nowMS := domain.NowMS()
			nextTurn := *turn
			nextCP := *cp
			shouldComplete := groupMaxTurns <= 0
			err = e.rdb.Tx(baseCtx, func(tx storage.RDBTx) error {
				msg, err := e.commitMessageWithMetaTx(baseCtx, tx, messageID, roomID, turn.ID, domain.MessageRoleCharacter, member.CharacterID, member.CharacterSnapshot.Name, replyText, "", metaJSON, observedBy)
				if err != nil {
					return err
				}
				committedMsg = msg
				if len(cp.LoadedSkills) > 0 {
					cur := *member
					if freshMembers, listErr := tx.Rooms().ListMembers(baseCtx, roomID); listErr == nil {
						for _, m := range freshMembers {
							if m.CharacterID == member.CharacterID {
								cur = m
								break
							}
						}
					}
					cur.ActorState.RetainedSkills = mergeRetainedSkills(cur.ActorState.RetainedSkills, cp.LoadedSkills)
					if err := tx.Rooms().UpsertMember(baseCtx, cur); err != nil {
						return err
					}
					retainedSkills = cur.ActorState.RetainedSkills
				}
				if groupMaxTurns > 0 {
					nextCP.ToolHistory = nil
					nextCP.LoadedSkills = nil
					nextCP.RemainingCalls = nil
					nextCP.PendingInvocationID = ""
					nextCP.PendingQuestionID = ""
					nextCP.PendingToolCallID = ""
					nextCP.ToolRounds = 0
					nextCP.Thinking = ""
					nextCP.GroupWaited = nil
					nextCP.ActorID = ""
					nextCP.GroupSteps++
					nextCP.Phase = "group_step_committed"
					nextCP.LastActorID = member.CharacterID
					nextCP.LastActorName = member.CharacterSnapshot.Name
					nextCP.LastReply = replyText
					cpBytes, _ := json.Marshal(nextCP)
					nextTurn.CheckpointJSON = string(cpBytes)
					shouldComplete = nextCP.GroupSteps >= groupMaxTurns
				}
				if shouldComplete {
					nextTurn.Status = domain.TurnStatusCompleted
					nextTurn.CompletedAt = &nowMS
					nextTurn.ErrorCode = ""
					nextTurn.ErrorMessage = ""
				}
				if groupMaxTurns > 0 || shouldComplete {
					return tx.Turns().Update(baseCtx, nextTurn)
				}
				return nil
			})
			if err != nil {
				e.finishFailed(baseCtx, roomID, turn, "internal", err.Error(), true)
				return actorStepResult{outcome: actorStepFailed}, false
			}
			if len(cp.LoadedSkills) > 0 {
				member.ActorState.RetainedSkills = retainedSkills
			}
			*cp = nextCP
			*turn = nextTurn

			e.events.Publish(roomID, "bubble.completed", map[string]any{
				"turn_id": turn.ID,
				"message": committedMsg,
			})
			if shouldComplete {
				donePayload := map[string]any{
					"turn_id": turn.ID,
					"status":  string(domain.TurnStatusCompleted),
				}
				if lastUsage != nil {
					donePayload["usage"] = lastUsage
				}
				e.hub.FinishTurn(roomID, turn.ID)
				e.events.Publish(roomID, "turn.completed", donePayload)
			}

			return actorStepResult{
				outcome:       actorStepCommitted,
				replyText:     replyText,
				message:       committedMsg,
				observedBy:    observedBy,
				usage:         lastUsage,
				models:        models,
				turnCompleted: shouldComplete,
			}, false
		}()
		if !keepGoing {
			return res
		}
	}
}

type interceptOutcome int

const (
	interceptNone interceptOutcome = iota
	interceptStop
	interceptCutIn
)

func (e *Engine) handlePostCancel(ctx context.Context, roomID string, turn *domain.Turn, room domain.Room, members []domain.RoomMember) (interceptOutcome, context.Context) {
	if e.hub.IsStopped(roomID, turn.ID) {
		e.finishCancelled(ctx, roomID, turn)
		return interceptStop, nil
	}
	cutInText, ok := e.hub.TakeCutIn(roomID, turn.ID)
	if !ok {
		return interceptNone, nil
	}

	observedBy := make([]string, 0, len(members)+1)
	if room.PersonaID != "" {
		observedBy = append(observedBy, room.PersonaID)
	}
	for _, m := range members {
		if m.Active {
			observedBy = append(observedBy, m.CharacterID)
		}
	}

	var cutInMsg domain.Message
	err := e.rdb.Tx(ctx, func(tx storage.RDBTx) error {
		msg, err := e.commitMessageTx(ctx, tx, roomID, turn.ID, domain.MessageRoleUser, room.PersonaID, room.PersonaSnapshot.Name, cutInText, "", observedBy)
		if err != nil {
			return err
		}
		cutInMsg = msg
		cpBytes, _ := json.Marshal(turnCheckpoint{
			UserMessageID: cutInMsg.ID,
			Phase:         "cut_in",
		})
		turn.CheckpointJSON = string(cpBytes)
		return tx.Turns().Update(ctx, *turn)
	})
	if err != nil {
		e.finishFailed(ctx, roomID, turn, "internal", err.Error(), true)
		return interceptStop, nil
	}

	e.events.Publish(roomID, "bubble.completed", map[string]any{
		"turn_id": turn.ID,
		"message": cutInMsg,
	})

	nextCtx, restarted := e.hub.RestartSpeculative(roomID, turn.ID)
	if !restarted {
		e.finishCancelled(ctx, roomID, turn)
		return interceptStop, nil
	}
	return interceptCutIn, nextCtx
}

func (e *Engine) commitMessageTx(
	ctx context.Context,
	tx storage.RDBTx,
	roomID, turnID string,
	role domain.MessageRole,
	authorID, authorName, content, locationTag string,
	observedBy []string,
) (domain.Message, error) {
	return e.commitMessageWithMetaTx(ctx, tx, "", roomID, turnID, role, authorID, authorName, content, locationTag, "", observedBy)
}

func (e *Engine) commitMessageWithMetaTx(
	ctx context.Context,
	tx storage.RDBTx,
	id, roomID, turnID string,
	role domain.MessageRole,
	authorID, authorName, content, locationTag, metadataJSON string,
	observedBy []string,
) (domain.Message, error) {
	if id == "" {
		id = domain.NewID()
	}
	msg, err := tx.Messages().Append(ctx, domain.Message{
		ID:           id,
		RoomID:       roomID,
		TurnID:       turnID,
		Role:         role,
		AuthorID:     authorID,
		AuthorName:   authorName,
		Content:      content,
		ObservedBy:   observedBy,
		LocationTag:  locationTag,
		MetadataJSON: metadataJSON,
		CreatedAt:    domain.NowMS(),
	})
	if err != nil {
		return domain.Message{}, err
	}
	payloadBytes, _ := json.Marshal(outbox.Payload{
		Scope:      "room:" + roomID,
		OwnerID:    authorID,
		ObservedBy: observedBy,
		Text:       content,
		OccurredAt: msg.CreatedAt,
	})
	if _, err := tx.Outbox().Enqueue(ctx, domain.OutboxEntry{
		EntityType:  "message",
		EntityID:    msg.ID,
		Op:          domain.OutboxOpUpsert,
		Revision:    msg.Seq,
		PayloadJSON: string(payloadBytes),
		Status:      domain.OutboxStatusPending,
	}); err != nil {
		return domain.Message{}, err
	}
	return msg, nil
}

func (e *Engine) schedulePostCommit(
	room domain.Room,
	member domain.RoomMember,
	members []domain.RoomMember,
	turnID, confirmedText string,
	observedBy []string,
	models ResolvedModels,
) {
	e.bgWG.Add(1)
	go func() {
		defer e.bgWG.Done()
		ctx := context.Background()
		snap := e.providers.Snapshot()
		defer snap.Close()

		identity := "Character: " + member.CharacterSnapshot.Name
		if member.CharacterSnapshot.Personality != "" {
			identity += "\nPersonality: " + member.CharacterSnapshot.Personality
		}

		if snap.Gateway != nil && models.MemoryModel != "" {
			memoryChat := NewUsageChat(snap.Gateway, e.rdb, room.ID, turnID, member.CharacterID, "memory")
			if _, err := memory.ExtractAndStoreMemories(ctx, e.rdb, memoryChat, memory.ExtractMemoriesParams{
				RoomID:          room.ID,
				ActorID:         member.CharacterID,
				ActorName:       member.CharacterSnapshot.Name,
				TurnID:          turnID,
				Identity:        identity,
				MemoryModel:     models.MemoryModel,
				ReasoningEffort: models.MemoryReasoningEffort,
				ConfirmedText:   confirmedText,
				ObservedBy:      []string{member.CharacterID},
				NowMS:           domain.NowMS(),
			}); err != nil {
				e.logger.Warn("post-commit memory extraction failed", "turn_id", turnID, "error", err)
			}
		}

		if snap.Decisions != nil && models.DecisionModel != "" {
			if snap.Gateway != nil && models.MemoryModel != "" {
				if err := e.updatePostCommitGoals(ctx, snap, room.ID, member.CharacterID, turnID, identity, confirmedText, models); err != nil {
					e.logger.Warn("post-commit goal update failed", "turn_id", turnID, "actor_id", member.CharacterID, "error", err)
				}
			}
			targetIDs := make([]string, 0, len(members)+1)
			if room.PersonaID != "" {
				targetIDs = append(targetIDs, room.PersonaID)
			}
			for _, m := range members {
				if m.Active && m.CharacterID != member.CharacterID {
					targetIDs = append(targetIDs, m.CharacterID)
				}
			}
			nextState, changed, err := memory.AppraiseState(ctx, snap.Decisions, memory.AppraiseStateParams{
				ActorName:     member.CharacterSnapshot.Name,
				DecisionModel: models.DecisionModel,
				CurrentState:  member.ActorState,
				TargetIDs:     targetIDs,
				ConfirmedText: confirmedText,
				NowMS:         domain.NowMS(),
			})
			if err != nil {
				e.logger.Warn("post-commit state appraisal failed", "turn_id", turnID, "error", err)
			} else if changed {
				_ = e.rdb.Tx(ctx, func(tx storage.RDBTx) error {
					members, err := tx.Rooms().ListMembers(ctx, room.ID)
					if err != nil {
						return err
					}
					for _, cur := range members {
						if cur.CharacterID == member.CharacterID {
							cur.ActorState.Self = nextState.Self
							cur.ActorState.StateUpdatedAt = nextState.StateUpdatedAt
							cur.ActorState.Relationships = nextState.Relationships
							cur.ActorState.RelationshipsUpdatedAt = nextState.RelationshipsUpdatedAt
							return tx.Rooms().UpsertMember(ctx, cur)
						}
					}
					return nil
				})
			}
		}
		_ = observedBy
	}()
}

func (e *Engine) updatePostCommitGoals(ctx context.Context, snap ProviderSnapshot, roomID, characterID, turnID, identity, confirmedText string, models ResolvedModels) error {
	members, err := e.rdb.Rooms().ListMembers(ctx, roomID)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(members, func(m domain.RoomMember) bool { return m.CharacterID == characterID && m.Active })
	if i < 0 {
		return nil
	}
	state := members[i].ActorState
	deps := memory.Deps{
		Chat:      NewUsageChat(snap.Gateway, e.rdb, roomID, turnID, characterID, "goals"),
		Decisions: snap.Decisions,
	}
	goals, changed, err := memory.UpdateGoals(ctx, deps, memory.UpdateGoalsParams{
		Identity: identity, ConfirmedText: confirmedText, CurrentGoals: state.Goals,
		DecisionModel: models.DecisionModel, MemoryModel: models.MemoryModel,
		ReasoningEffort: models.MemoryReasoningEffort, NowMS: domain.NowMS(),
	})
	if err != nil || !changed {
		return err
	}
	var revision int64
	err = e.rdb.Tx(ctx, func(tx storage.RDBTx) error {
		current, err := tx.Rooms().ListMembers(ctx, roomID)
		if err != nil {
			return err
		}
		for _, cur := range current {
			if cur.CharacterID != characterID || !cur.Active {
				continue
			}
			// A newer update or compaction can invalidate the goal IDs shown to the model.
			if cur.ActorState.GoalsRevision != state.GoalsRevision || !goalsEqual(cur.ActorState.Goals, state.Goals) {
				return nil
			}
			cur.ActorState.Goals = goals
			cur.ActorState.GoalsRevision++
			revision = cur.ActorState.GoalsRevision
			return tx.Rooms().UpsertMember(ctx, cur)
		}
		return nil
	})
	if err == nil && revision > 0 {
		if goals == nil {
			goals = []domain.CharacterGoal{}
		}
		e.events.Publish(roomID, "actor.goals_updated", map[string]any{
			"turn_id": turnID, "actor_id": characterID, "goals": goals, "goals_revision": revision,
		})
	}
	return err
}

func (e *Engine) finishCancelled(ctx context.Context, roomID string, turn *domain.Turn) {
	nowMS := domain.NowMS()
	turn.Status = domain.TurnStatusCancelled
	turn.CompletedAt = &nowMS
	_ = e.rdb.Turns().Update(ctx, *turn)
	e.hub.FinishTurn(roomID, turn.ID)
	e.events.Publish(roomID, "turn.completed", map[string]any{
		"turn_id": turn.ID,
		"status":  string(domain.TurnStatusCancelled),
	})
}

func (e *Engine) finishFailed(ctx context.Context, roomID string, turn *domain.Turn, code, msg string, retryable bool) {
	nowMS := domain.NowMS()
	turn.Status = domain.TurnStatusFailed
	turn.ErrorCode = code
	turn.ErrorMessage = msg
	turn.CompletedAt = &nowMS
	_ = e.rdb.Turns().Update(ctx, *turn)
	e.hub.FinishTurn(roomID, turn.ID)
	e.events.Publish(roomID, "turn.failed", map[string]any{
		"turn_id": turn.ID,
		"error": map[string]any{
			"code":      code,
			"message":   msg,
			"retryable": retryable,
		},
	})
}
