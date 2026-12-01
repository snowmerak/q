package runtime_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/snowmerak/q/v2/pkg/app/config"
	"github.com/snowmerak/q/v2/pkg/domain"
	"github.com/snowmerak/q/v2/pkg/llm/decisions"
	"github.com/snowmerak/q/v2/pkg/llm/gateway"
	"github.com/snowmerak/q/v2/pkg/memory"
	"github.com/snowmerak/q/v2/pkg/runtime"
	"github.com/snowmerak/q/v2/pkg/storage"
	"github.com/snowmerak/q/v2/pkg/storage/rdb/sqlite"
	"github.com/snowmerak/q/v2/pkg/storage/search/blevehnsw"
)

type staticProviders struct {
	snap runtime.ProviderSnapshot
}

func (s staticProviders) Snapshot() runtime.ProviderSnapshot { return s.snap }

func newRuntimeFixture(t *testing.T, upstream http.Handler, extraPrefs *domain.ModelPrefs, configure ...func(*config.Config, string)) (*runtime.Engine, storage.RDBStore, string) {
	t.Helper()
	srv := httptest.NewServer(upstream)
	t.Cleanup(srv.Close)

	dir := t.TempDir()
	rdb, err := sqlite.Open(t.Context(), filepath.Join(dir, "q.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rdb.Close() })

	idx, err := blevehnsw.Open(filepath.Join(dir, "index"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = idx.Close() })

	cfg := config.Default()
	cfg.LLM.Providers = []gateway.ProviderConfig{{
		ID:      "mock",
		Type:    "openai-compatible",
		Enabled: true,
		BaseURL: srv.URL + "/v1",
	}}
	cfg.LLM.Roles.ChatModel = "mock/chat-1"
	cfg.LLM.Roles.MemoryModel = "mock/chat-1"
	for _, apply := range configure {
		apply(&cfg, srv.URL+"/v1")
	}
	dec, err := decisions.NewRegistry(cfg.Decisions, nil)
	if err != nil {
		t.Fatal(err)
	}

	gw, err := gateway.NewContext(t.Context(), cfg.GatewayConfig())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = gw.Close() })

	ctx := t.Context()
	persona, err := rdb.Personas().Create(ctx, domain.Persona{Name: "Alex", Description: "Traveler"})
	if err != nil {
		t.Fatal(err)
	}
	char, err := rdb.Characters().Create(ctx, domain.Character{
		Name:        "Noa",
		Personality: "Calm and observant",
		ModelPrefs:  extraPrefs,
	})
	if err != nil {
		t.Fatal(err)
	}
	room, err := rdb.Rooms().Create(ctx, domain.Room{
		Title:           "Station",
		Mode:            domain.RoomModeDirect,
		PersonaID:       persona.ID,
		PersonaSnapshot: persona,
	}, []domain.RoomMember{{
		CharacterID:       char.ID,
		CharacterSnapshot: char,
		Active:            true,
	}})
	if err != nil {
		t.Fatal(err)
	}

	eng := runtime.NewEngine(rdb, idx, staticProviders{snap: runtime.ProviderSnapshot{
		Config:    cfg,
		Gateway:   gw,
		Decisions: dec,
	}}, nil)
	t.Cleanup(eng.Close)
	return eng, rdb, room.ID
}

func waitForEvent(t *testing.T, ch <-chan runtime.Event, target string, timeout time.Duration) runtime.Event {
	t.Helper()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		select {
		case ev, ok := <-ch:
			if !ok {
				t.Fatalf("event channel closed before receiving %s", target)
			}
			if ev.Type == target {
				return ev
			}
		case <-timer.C:
			t.Fatalf("timed out waiting for event %s", target)
		}
	}
}

func TestActorTurnPassesACPPreferencesAndApproval(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	roomDir := t.TempDir()
	eng, rdb, roomID := newRuntimeFixture(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/models" {
			_, _ = io.WriteString(w, `{"data":[{"id":"chat-1"}]}`)
			return
		}
		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"[]"},"finish_reason":"stop"}]}`)
	}), &domain.ModelPrefs{ACPMode: "character"}, func(cfg *config.Config, _ string) {
		cfg.LLM.Providers = append(cfg.LLM.Providers, gateway.ProviderConfig{
			ID: "agent", Type: "acp", Enabled: true,
			ACP: gateway.ACPConfig{
				Command: executable, Args: []string{"-test.run=^TestRuntimeACPAgent$"},
				WorkingDirectory: t.TempDir(), Mode: "default-mode", PermissionPolicy: "inherit",
				Environment: map[string]string{"Q_RUNTIME_ACP_CWD": roomDir},
			},
		})
		cfg.LLM.Roles.ChatModel = "agent/default"
		cfg.Tools.ApprovalMode = domain.ApprovalBypass
	})

	ctx := t.Context()
	members, err := rdb.Rooms().ListMembers(ctx, roomID)
	if err != nil || len(members) != 1 {
		t.Fatalf("members = %+v, error = %v", members, err)
	}
	auto := domain.ApprovalAutoDetection
	members[0].CharacterSnapshot.ApprovalPolicyOverride = &auto
	if err := rdb.Rooms().UpsertMember(ctx, members[0]); err != nil {
		t.Fatal(err)
	}
	room, err := rdb.Rooms().Get(ctx, roomID)
	if err != nil {
		t.Fatal(err)
	}
	request := domain.ApprovalRequest
	room.WorkDir = roomDir
	room.ApprovalModeOverride = &request
	room.ModelOverrides = &domain.ModelPrefs{ACPMode: "room-mode"}
	if _, err := rdb.Rooms().Update(ctx, room); err != nil {
		t.Fatal(err)
	}

	events, unsubscribe := eng.Events().Subscribe(roomID, 0)
	defer unsubscribe()
	if _, err := eng.SubmitTurn(ctx, roomID, runtime.SubmitTurnRequest{RequestID: "acp", Text: "Check the station."}); err != nil {
		t.Fatal(err)
	}
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for {
		select {
		case event := <-events:
			switch event.Type {
			case "turn.failed":
				t.Fatalf("actor turn failed: %+v", event.Data)
			case "turn.completed":
				messages, err := rdb.Messages().List(ctx, roomID, 0, 10)
				if err != nil || len(messages) != 2 || messages[1].Content != "ACP settings applied." {
					t.Fatalf("messages = %+v, error = %v", messages, err)
				}
				return
			}
		case <-timer.C:
			t.Fatal("timed out waiting for ACP actor turn")
		}
	}
}

func TestRuntimeACPAgent(t *testing.T) {
	roomCWD := os.Getenv("Q_RUNTIME_ACP_CWD")
	if roomCWD == "" {
		return
	}
	in, out := json.NewDecoder(os.Stdin), json.NewEncoder(os.Stdout)
	write := func(fields map[string]any) {
		t.Helper()
		fields["jsonrpc"] = "2.0"
		if err := out.Encode(fields); err != nil {
			t.Fatal(err)
		}
	}

	modeSet := false
	for {
		var message struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params struct {
				CWD        string `json:"cwd"`
				SessionID  string `json:"sessionId"`
				ConfigID   string `json:"configId"`
				Value      string `json:"value"`
				MCPServers []any  `json:"mcpServers"`
				Prompt     []struct {
					Text string `json:"text"`
				} `json:"prompt"`
			} `json:"params"`
		}
		if err := in.Decode(&message); err != nil {
			return
		}
		result := `{}`
		switch message.Method {
		case "initialize":
			result = `{"protocolVersion":1,"agentCapabilities":{"sessionCapabilities":{"close":{}}}}`
		case "session/new":
			sessionID := "probe"
			if message.Params.CWD == roomCWD {
				sessionID = "actor"
			}
			if message.Params.MCPServers == nil || len(message.Params.MCPServers) != 0 {
				t.Fatalf("mcpServers = %v", message.Params.MCPServers)
			}
			result = fmt.Sprintf(`{"sessionId":%q,"configOptions":[
				{"id":"mode","category":"mode","currentValue":"ask","options":[{"value":"room-mode"}]}]}`, sessionID)
		case "session/set_config_option":
			if message.Params.SessionID != "actor" || message.Params.ConfigID != "mode" || message.Params.Value != "room-mode" {
				t.Fatalf("unexpected ACP session configuration: %+v", message.Params)
			}
			modeSet = true
		case "session/prompt":
			if !modeSet || message.Params.SessionID != "actor" || len(message.Params.Prompt) != 1 ||
				!strings.Contains(message.Params.Prompt[0].Text, "Check the station.") {
				t.Fatalf("unexpected actor prompt: %+v", message.Params)
			}
			write(map[string]any{"id": "permission", "method": "session/request_permission", "params": json.RawMessage(`{
				"sessionId":"actor","toolCall":{"kind":"read","title":"Read notes"},
				"options":[{"optionId":"approve","kind":"allow_once"},{"optionId":"deny","kind":"reject_once"}]}`)})
			var permission struct {
				ID     string `json:"id"`
				Result struct {
					Outcome struct {
						OptionID string `json:"optionId"`
					} `json:"outcome"`
				} `json:"result"`
			}
			if err := in.Decode(&permission); err != nil || permission.ID != "permission" || permission.Result.Outcome.OptionID != "deny" {
				t.Fatalf("unexpected permission decision: %+v, error = %v", permission, err)
			}
			write(map[string]any{"method": "session/update", "params": json.RawMessage(`{"sessionId":"actor",
				"update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"ACP settings applied."}}}`)})
			result = `{"stopReason":"end_turn"}`
		case "session/close":
		default:
			t.Fatalf("unexpected ACP method %q", message.Method)
		}
		write(map[string]any{"id": message.ID, "result": json.RawMessage(result)})
	}
}

func TestDirectStreamingIdempotencyAndReplay(t *testing.T) {
	eng, rdb, roomID := newRuntimeFixture(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			_, _ = io.WriteString(w, `{"object":"list","data":[{"id":"chat-1"}]}`)
		case "/v1/chat/completions":
			body, _ := io.ReadAll(r.Body)
			var req struct {
				Stream bool `json:"stream"`
			}
			_ = json.Unmarshal(body, &req)
			if req.Stream {
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = io.WriteString(w, "data: {\"id\":\"c1\",\"object\":\"chat.completion.chunk\",\"model\":\"chat-1\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"Tea is \"}}]}\n\n")
				_, _ = io.WriteString(w, "data: {\"id\":\"c1\",\"object\":\"chat.completion.chunk\",\"model\":\"chat-1\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"ready.\"},\"finish_reason\":\"stop\"}]}\n\n")
				_, _ = io.WriteString(w, "data: [DONE]\n\n")
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"id":"r1","object":"chat.completion","model":"chat-1","choices":[{"index":0,"message":{"role":"assistant","content":"[]"},"finish_reason":"stop"}]}`)
		}
	}), nil)

	ch, unsub := eng.Events().Subscribe(roomID, 0)
	defer unsub()

	res, err := eng.SubmitTurn(t.Context(), roomID, runtime.SubmitTurnRequest{
		RequestID: "req-1",
		Text:      "Any tea left?",
	})
	if err != nil {
		t.Fatalf("SubmitTurn: %v", err)
	}

	var sawDeltaID string
	var sawCompletedID string
	var lastEventID int64
	timeout := time.After(5 * time.Second)
	for {
		select {
		case ev := <-ch:
			lastEventID = ev.ID
			switch ev.Type {
			case "bubble.delta":
				m := ev.Data.(map[string]any)
				sawDeltaID, _ = m["message_id"].(string)
			case "bubble.completed":
				m := ev.Data.(map[string]any)
				msg := m["message"].(domain.Message)
				sawCompletedID = msg.ID
			case "turn.completed":
				goto DONE
			case "turn.failed":
				t.Fatalf("unexpected turn.failed: %#v", ev.Data)
			}
		case <-timeout:
			t.Fatal("timed out waiting for turn.completed")
		}
	}
DONE:
	if sawDeltaID == "" || sawDeltaID != sawCompletedID {
		t.Fatalf("delta message_id=%q != completed message.id=%q", sawDeltaID, sawCompletedID)
	}

	msgs, err := rdb.Messages().List(t.Context(), roomID, 0, 10)
	if err != nil || len(msgs) != 2 {
		t.Fatalf("expected 2 committed messages, got %d (err=%v)", len(msgs), err)
	}
	if msgs[1].Content != "Tea is ready." {
		t.Fatalf("reply content = %q", msgs[1].Content)
	}

	// Idempotent replay with same request_id + same text.
	replay, err := eng.SubmitTurn(t.Context(), roomID, runtime.SubmitTurnRequest{
		RequestID: "req-1",
		Text:      "Any tea left?",
	})
	if err != nil || !replay.AlreadyCompleted || replay.Turn.ID != res.Turn.ID {
		t.Fatalf("expected AlreadyCompleted replay, got %+v err=%v", replay, err)
	}

	// Same request_id with different text -> ErrIdempotencyConflict.
	if _, err := eng.SubmitTurn(t.Context(), roomID, runtime.SubmitTurnRequest{
		RequestID: "req-1",
		Text:      "Actually coffee.",
	}); !errors.Is(err, runtime.ErrIdempotencyConflict) {
		t.Fatalf("expected ErrIdempotencyConflict, got %v", err)
	}

	// Last-Event-ID replay from 1 returns newer events immediately.
	replayCh, unsubReplay := eng.Events().Subscribe(roomID, 1)
	defer unsubReplay()
	var replayed []int64
	for len(replayCh) > 0 {
		ev := <-replayCh
		replayed = append(replayed, ev.ID)
	}
	if len(replayed) == 0 || replayed[0] != 2 || replayed[len(replayed)-1] != lastEventID {
		t.Fatalf("unexpected Last-Event-ID replay IDs: %v (last=%d)", replayed, lastEventID)
	}
}

func TestTurnRetryFromCheckpointAndCompaction(t *testing.T) {
	var failFirst atomic.Bool
	failFirst.Store(true)
	var compactionSummaryCalled atomic.Bool

	eng, rdb, roomID := newRuntimeFixture(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			_, _ = io.WriteString(w, `{"object":"list","data":[{"id":"chat-1"}]}`)
		case "/v1/chat/completions":
			body, _ := io.ReadAll(r.Body)
			var req struct {
				Stream   bool `json:"stream"`
				Messages []struct {
					Content string `json:"content"`
				} `json:"messages"`
			}
			_ = json.Unmarshal(body, &req)
			if !req.Stream && len(req.Messages) > 0 && strings.Contains(req.Messages[0].Content, "running memory summary") {
				compactionSummaryCalled.Store(true)
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"id":"sum1","object":"chat.completion","model":"chat-1","choices":[{"index":0,"message":{"role":"assistant","content":"Compacted summary of earlier turns."},"finish_reason":"stop"}]}`)
				return
			}
			if !req.Stream && len(req.Messages) > 0 && strings.Contains(req.Messages[0].Content, "value/principle candidates") {
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"id":"val1","object":"chat.completion","model":"chat-1","choices":[{"index":0,"message":{"role":"assistant","content":"[\"Always verify coordinates twice.\"]"},"finish_reason":"stop"}]}`)
				return
			}
			if !req.Stream {
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"id":"r1","object":"chat.completion","model":"chat-1","choices":[{"index":0,"message":{"role":"assistant","content":"[]"},"finish_reason":"stop"}]}`)
				return
			}
			if failFirst.Swap(false) {
				http.Error(w, "temporary failure", http.StatusBadGateway)
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, "data: {\"id\":\"c2\",\"object\":\"chat.completion.chunk\",\"model\":\"chat-1\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"Recovered cleanly.\"},\"finish_reason\":\"stop\"}]}\n\n")
			_, _ = io.WriteString(w, "data: [DONE]\n\n")
		}
	}), &domain.ModelPrefs{ContextWindowOverride: 400})

	// Seed long prior messages so input exceeds 85% of 400 tokens on retry.
	members, _ := rdb.Rooms().ListMembers(t.Context(), roomID)
	actorID := members[0].CharacterID
	room, _ := rdb.Rooms().Get(t.Context(), roomID)
	seedTurn, _, err := rdb.Turns().CreateOrGetIdempotent(t.Context(), domain.Turn{
		RoomID:    roomID,
		RequestID: "seed-req",
		InputHash: "seed-hash",
		Status:    domain.TurnStatusCompleted,
	})
	if err != nil {
		t.Fatal(err)
	}
	longChunk := strings.Repeat("northern lighthouse signal log entry ", 16)
	for range 3 {
		if _, err := rdb.Messages().Append(t.Context(), domain.Message{
			RoomID:     roomID,
			TurnID:     seedTurn.ID,
			Role:       domain.MessageRoleUser,
			AuthorID:   room.PersonaID,
			AuthorName: "Alex",
			Content:    longChunk,
			ObservedBy: []string{room.PersonaID, actorID},
		}); err != nil {
			t.Fatal(err)
		}
	}

	ch, unsub := eng.Events().Subscribe(roomID, 0)
	defer unsub()

	res, err := eng.SubmitTurn(t.Context(), roomID, runtime.SubmitTurnRequest{
		RequestID: "req-fail-retry",
		Text:      "Check the lighthouse log.",
	})
	if err != nil {
		t.Fatal(err)
	}
	waitForEvent(t, ch, "turn.failed", 5*time.Second)

	if _, err := eng.RetryTurn(t.Context(), roomID, res.Turn.ID); err != nil {
		t.Fatalf("RetryTurn: %v", err)
	}
	waitForEvent(t, ch, "turn.completed", 5*time.Second)

	if !compactionSummaryCalled.Load() {
		t.Fatal("expected 85% budget compaction to summarize older messages")
	}
	updatedMembers, _ := rdb.Rooms().ListMembers(t.Context(), roomID)
	if updatedMembers[0].ActorState.CompressedMemo == "" || updatedMembers[0].ActorState.CompactedThroughSeq == 0 {
		t.Fatalf("expected updated CompressedMemo and CompactedThroughSeq, got %+v", updatedMembers[0].ActorState)
	}
	job, err := rdb.Memories().ClaimNextValueJob(t.Context(), domain.NowMS()+10000)
	if err != nil || job == nil {
		t.Fatalf("expected queued value_job from compaction, job=%v err=%v", job, err)
	}
}

func TestRetryTurnRejectsSupersededTurn(t *testing.T) {
	for _, scenario := range []struct {
		name   string
		status domain.TurnStatus
	}{
		{name: "failed", status: domain.TurnStatusFailed},
		{name: "orphan_running", status: domain.TurnStatusRunning},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			var completions atomic.Int32
			memoryCall := make(chan struct{}, 1)
			eng, rdb, roomID := newRuntimeFixture(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/v1/models":
					_, _ = io.WriteString(w, `{"object":"list","data":[{"id":"chat-1"}]}`)
				case "/v1/chat/completions":
					call := completions.Add(1)
					var req struct {
						Stream bool `json:"stream"`
					}
					if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
						t.Errorf("decode completion request: %v", err)
						http.Error(w, "invalid request", http.StatusBadRequest)
						return
					}
					if !req.Stream {
						w.Header().Set("Content-Type", "application/json")
						_, _ = io.WriteString(w, `{"choices":[{"index":0,"message":{"role":"assistant","content":"[]"}}]}`)
						select {
						case memoryCall <- struct{}{}:
						default:
						}
						return
					}
					if call == 1 {
						http.Error(w, "first turn failed", http.StatusBadGateway)
						return
					}
					w.Header().Set("Content-Type", "text/event-stream")
					_, _ = io.WriteString(w, `data: {"choices":[{"index":0,"delta":{"content":"Second turn reply"},"finish_reason":"stop"}]}`+"\n\ndata: [DONE]\n\n")
				default:
					http.NotFound(w, r)
				}
			}), nil)

			ctx := t.Context()
			events, unsubscribe := eng.Events().Subscribe(roomID, 0)
			defer unsubscribe()
			firstReq := runtime.SubmitTurnRequest{RequestID: "turn-1", Text: "First prompt"}
			first, err := eng.SubmitTurn(ctx, roomID, firstReq)
			if err != nil {
				t.Fatal(err)
			}
			waitForEvent(t, events, "turn.failed", 5*time.Second)
			if scenario.status == domain.TurnStatusRunning {
				// Simulate a persisted running turn with no active room slot.
				orphan := first.Turn
				if err := rdb.Turns().Update(ctx, orphan); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := eng.SubmitTurn(ctx, roomID, runtime.SubmitTurnRequest{RequestID: "turn-2", Text: "Second prompt"}); err != nil {
				t.Fatal(err)
			}
			waitForEvent(t, events, "turn.completed", 5*time.Second)
			select {
			case <-memoryCall:
			case <-time.After(5 * time.Second):
				t.Fatal("timed out waiting for post-commit memory extraction")
			}

			messagesBefore := countTurnMessages(t, rdb, roomID, first.Turn.ID)
			callsBefore := completions.Load()
			if _, err := eng.RetryTurn(ctx, roomID, first.Turn.ID); !errors.Is(err, runtime.ErrTurnNotRetryable) {
				t.Errorf("RetryTurn returned %v, want ErrTurnNotRetryable", err)
			}
			if _, err := eng.SubmitTurn(ctx, roomID, firstReq); !errors.Is(err, runtime.ErrTurnNotRetryable) {
				t.Errorf("SubmitTurn replay returned %v, want ErrTurnNotRetryable", err)
			}
			eng.Close()
			if callsAfter := completions.Load(); callsAfter != callsBefore {
				t.Errorf("LLM calls increased from %d to %d after rejected resumption", callsBefore, callsAfter)
			}
			if messagesAfter := countTurnMessages(t, rdb, roomID, first.Turn.ID); messagesAfter != messagesBefore {
				t.Errorf("message count under first turn changed from %d to %d after rejected resumption", messagesBefore, messagesAfter)
			}
		})
	}
}

func countTurnMessages(t *testing.T, rdb storage.RDBStore, roomID, turnID string) int {
	t.Helper()
	messages, err := rdb.Messages().List(t.Context(), roomID, 0, 20)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, msg := range messages {
		if msg.TurnID == turnID {
			count++
		}
	}
	return count
}

func TestInterceptStopAndCutIn(t *testing.T) {
	firstStarted := make(chan struct{}, 2)
	secondPromptSawCutIn := make(chan bool, 1)
	var callNum atomic.Int32

	eng, rdb, roomID := newRuntimeFixture(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			_, _ = io.WriteString(w, `{"object":"list","data":[{"id":"chat-1"}]}`)
		case "/v1/chat/completions":
			body, _ := io.ReadAll(r.Body)
			var req struct {
				Stream bool `json:"stream"`
			}
			_ = json.Unmarshal(body, &req)
			if !req.Stream {
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"id":"r1","object":"chat.completion","model":"chat-1","choices":[{"index":0,"message":{"role":"assistant","content":"[]"},"finish_reason":"stop"}]}`)
				return
			}
			n := callNum.Add(1)
			w.Header().Set("Content-Type", "text/event-stream")
			flusher := w.(http.Flusher)
			if n == 1 || n == 2 {
				_, _ = io.WriteString(w, "data: {\"id\":\"c1\",\"object\":\"chat.completion.chunk\",\"model\":\"chat-1\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"partial...\"}}]}\n\n")
				flusher.Flush()
				firstStarted <- struct{}{}
				<-r.Context().Done()
				return
			}
			secondPromptSawCutIn <- strings.Contains(string(body), "Wait, bring umbrella instead!")
			_, _ = io.WriteString(w, "data: {\"id\":\"c2\",\"object\":\"chat.completion.chunk\",\"model\":\"chat-1\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"Got it, umbrella packed.\"},\"finish_reason\":\"stop\"}]}\n\n")
			_, _ = io.WriteString(w, "data: [DONE]\n\n")
		}
	}), nil)

	ch, unsub := eng.Events().Subscribe(roomID, 0)
	defer unsub()

	// Test 1: Stop discards uncommitted partial bubble.
	resStop, err := eng.SubmitTurn(t.Context(), roomID, runtime.SubmitTurnRequest{
		RequestID: "req-stop",
		Text:      "Pack our bags.",
	})
	if err != nil {
		t.Fatal(err)
	}
	<-firstStarted
	if !eng.Intercept(roomID, "") {
		t.Fatal("expected Intercept stop accepted")
	}
	evStop := waitForEvent(t, ch, "turn.completed", 5*time.Second)
	if evStop.Data.(map[string]any)["status"] != "cancelled" {
		t.Fatalf("expected cancelled turn.completed, got %#v", evStop.Data)
	}
	turnStop, _ := rdb.Turns().Get(t.Context(), resStop.Turn.ID)
	if turnStop.Status != domain.TurnStatusCancelled {
		t.Fatalf("turn status = %s, want cancelled", turnStop.Status)
	}
	msgsAfterStop, _ := rdb.Messages().List(t.Context(), roomID, 0, 10)
	if len(msgsAfterStop) != 1 {
		t.Fatalf("expected only user message committed after stop, got %d", len(msgsAfterStop))
	}

	// Test 2: Cut-in discards uncommitted bubble, commits cut-in user message, and replies to cut-in.
	if _, err := eng.SubmitTurn(t.Context(), roomID, runtime.SubmitTurnRequest{
		RequestID: "req-cutin",
		Text:      "What are we bringing?",
	}); err != nil {
		t.Fatal(err)
	}
	<-firstStarted
	if !eng.Intercept(roomID, "Wait, bring umbrella instead!") {
		t.Fatal("expected Intercept cut_in accepted")
	}
	evDone := waitForEvent(t, ch, "turn.completed", 5*time.Second)
	if evDone.Data.(map[string]any)["status"] != "completed" {
		t.Fatalf("expected completed after cut_in, got %#v", evDone.Data)
	}
	if !<-secondPromptSawCutIn {
		t.Fatal("expected restarted generation prompt to contain cut-in message")
	}
	msgsFinal, _ := rdb.Messages().List(t.Context(), roomID, 0, 20)
	// Previous user(1) + req-cutin user(1) + cut_in user(1) + assistant(1) = 4
	if len(msgsFinal) != 4 || msgsFinal[3].Content != "Got it, umbrella packed." {
		t.Fatalf("unexpected final messages: %+v", msgsFinal)
	}
}

func TestThinkingStreamingPersistenceAndCompactionEvent(t *testing.T) {
	eng, rdb, roomID := newRuntimeFixture(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			_, _ = io.WriteString(w, `{"object":"list","data":[{"id":"chat-1"}]}`)
		case "/v1/chat/completions":
			body, _ := io.ReadAll(r.Body)
			var req struct {
				Stream   bool `json:"stream"`
				Messages []struct {
					Content string `json:"content"`
				} `json:"messages"`
			}
			_ = json.Unmarshal(body, &req)
			if !req.Stream && len(req.Messages) > 0 && strings.Contains(req.Messages[0].Content, "running memory summary") {
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"id":"sum1","object":"chat.completion","model":"chat-1","choices":[{"index":0,"message":{"role":"assistant","content":"Compacted summary."},"finish_reason":"stop"}]}`)
				return
			}
			if !req.Stream {
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"id":"r1","object":"chat.completion","model":"chat-1","choices":[{"index":0,"message":{"role":"assistant","content":"[]"},"finish_reason":"stop"}]}`)
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, "data: {\"id\":\"c1\",\"object\":\"chat.completion.chunk\",\"model\":\"chat-1\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"reasoning_content\":\"checking notes; \",\"content\":\"<th\"}}]}\n\n")
			_, _ = io.WriteString(w, "data: {\"id\":\"c2\",\"object\":\"chat.completion.chunk\",\"model\":\"chat-1\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"ink>silent step</th\"}}]}\n\n")
			_, _ = io.WriteString(w, `data: {"id":"c3","object":"chat.completion.chunk","model":"chat-1","choices":[{"index":0,"delta":{"content":"ink>Visible answer."},"finish_reason":"stop"}]}`+"\n\n")
			_, _ = io.WriteString(w, "data: [DONE]\n\n")
		}
	}), &domain.ModelPrefs{ContextWindowOverride: 400})

	// Seed long messages so compaction triggers during the turn.
	members, _ := rdb.Rooms().ListMembers(t.Context(), roomID)
	actorID := members[0].CharacterID
	room, _ := rdb.Rooms().Get(t.Context(), roomID)
	seedTurn, _, err := rdb.Turns().CreateOrGetIdempotent(t.Context(), domain.Turn{
		RoomID:    roomID,
		RequestID: "seed-think-req",
		InputHash: "seed-think-hash",
		Status:    domain.TurnStatusCompleted,
	})
	if err != nil {
		t.Fatal(err)
	}
	longChunk := strings.Repeat("compaction trigger log entry ", 18)
	for range 3 {
		if _, err := rdb.Messages().Append(t.Context(), domain.Message{
			RoomID:     roomID,
			TurnID:     seedTurn.ID,
			Role:       domain.MessageRoleUser,
			AuthorID:   room.PersonaID,
			AuthorName: "Alex",
			Content:    longChunk,
			ObservedBy: []string{room.PersonaID, actorID},
		}); err != nil {
			t.Fatal(err)
		}
	}

	ch, unsub := eng.Events().Subscribe(roomID, 0)
	defer unsub()

	if _, err := eng.SubmitTurn(t.Context(), roomID, runtime.SubmitTurnRequest{
		RequestID: "req-think",
		Text:      "Summarize clearly.",
	}); err != nil {
		t.Fatal(err)
	}

	var compEv runtime.Event
	var thinkDeltas strings.Builder
	var sawCompleted bool
	deadline := time.After(5 * time.Second)
	for !sawCompleted {
		select {
		case ev := <-ch:
			switch ev.Type {
			case "room.compacted":
				compEv = ev
			case "thinking.delta":
				if m, ok := ev.Data.(map[string]any); ok {
					thinkDeltas.WriteString(fmt.Sprint(m["delta"]))
				}
			case "turn.completed":
				sawCompleted = true
			}
		case <-deadline:
			t.Fatal("timed out waiting for turn.completed")
		}
	}

	compData, _ := compEv.Data.(map[string]any)
	if compData == nil || compData["character_id"] != actorID || compData["compacted_through_seq"] == nil {
		t.Fatalf("expected room.compacted event with character_id & compacted_through_seq, got %#v", compEv)
	}
	if !strings.Contains(thinkDeltas.String(), "checking notes;") || !strings.Contains(thinkDeltas.String(), "silent step") {
		t.Fatalf("expected thinking.delta stream, got %q", thinkDeltas.String())
	}

	msgs, _ := rdb.Messages().List(t.Context(), roomID, 0, 20)
	last := msgs[len(msgs)-1]
	if last.Content != "Visible answer." {
		t.Fatalf("expected <think> stripped from content, got %q", last.Content)
	}
	var meta map[string]any
	if err := json.Unmarshal([]byte(last.MetadataJSON), &meta); err != nil {
		t.Fatalf("unmarshal MetadataJSON: %v", err)
	}
	if meta["thinking"] != "checking notes; silent step" {
		t.Fatalf("expected metadata thinking persisted, got %#v", meta)
	}
}

func TestBuildActorPromptUsesOnlyMatchingPersonaCharacterProfile(t *testing.T) {
	room := domain.Room{
		Mode: domain.RoomModeGroup,
		PersonaSnapshot: domain.Persona{
			Name:        "Player",
			Description: "Traveler",
			CharacterProfiles: map[string]domain.PersonaCharacterProfile{
				"a":     {FirstImpression: "  A familiar face.\n", Settings: "\tYou grew up together. "},
				"b":     {FirstImpression: "An unexpected guest.", Settings: "You met at the station."},
				"blank": {FirstImpression: " \n", Settings: "\t "},
			},
		},
	}
	const impressionHeading = "Your First Impression of Player:"
	const settingsHeading = "Persona Settings for Your Relationship with Player:"
	for _, tc := range []struct {
		name       string
		memberID   string
		snapshotID string
		want       []string
		absent     []string
	}{
		{
			name:       "member ID takes precedence",
			memberID:   "a",
			snapshotID: "b",
			want: []string{
				"Conversation Partner (User): Player \u2014 Traveler\n\n" + impressionHeading + "\nA familiar face.\n",
				"\n" + settingsHeading + "\nYou grew up together.\n",
			},
			absent: []string{"An unexpected guest.", "You met at the station."},
		},
		{
			name:       "snapshot ID fallback",
			snapshotID: "b",
			want: []string{
				"\n" + impressionHeading + "\nAn unexpected guest.\n",
				"\n" + settingsHeading + "\nYou met at the station.\n",
			},
			absent: []string{"A familiar face.", "You grew up together."},
		},
		{
			name:       "character without a profile",
			memberID:   "c",
			snapshotID: "a",
			absent:     []string{impressionHeading, settingsHeading},
		},
		{
			name:     "whitespace-only profile",
			memberID: "blank",
			absent:   []string{impressionHeading, settingsHeading},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			member := domain.RoomMember{
				CharacterID:       tc.memberID,
				CharacterSnapshot: domain.Character{ID: tc.snapshotID, Name: "Actor"},
			}
			prompt, err := runtime.BuildActorPrompt(room, member, nil, nil, 4096)
			if err != nil {
				t.Fatal(err)
			}
			for _, msg := range tc.want {
				if !strings.Contains(prompt.Messages[0].Content, msg) {
					t.Errorf("system prompt missing %q: %s", msg, prompt.Messages[0].Content)
				}
			}
			for _, text := range tc.absent {
				for _, msg := range prompt.Messages {
					if strings.Contains(msg.Content, text) {
						t.Errorf("prompt contains %q: %s", text, msg.Content)
					}
				}
			}
		})
	}
}

func TestManualRoomCompactionLocksAndRecordsUsage(t *testing.T) {
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	eng, rdb, roomID := newRuntimeFixture(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			_, _ = io.WriteString(w, `{"data":[{"id":"chat-1","context_length":32768}]}`)
		case "/v1/chat/completions":
			body, err := io.ReadAll(r.Body)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			text := "[]"
			if strings.Contains(string(body), "running memory summary") {
				started <- struct{}{}
				select {
				case <-release:
				case <-r.Context().Done():
					return
				}
				text = "The character found an old map."
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w, `{"choices":[{"message":{"role":"assistant","content":%q}}],"usage":{"prompt_tokens":10,"completion_tokens":2,"prompt_tokens_details":{"cached_tokens":3,"cache_write_tokens":4}}}`, text)
		default:
			http.NotFound(w, r)
		}
	}), nil)
	ctx := t.Context()
	members, err := rdb.Rooms().ListMembers(ctx, roomID)
	if err != nil || len(members) != 1 {
		t.Fatalf("room members = %+v, err=%v", members, err)
	}
	actorID := members[0].CharacterID
	if _, err := eng.CompactRoom(ctx, "missing", ""); !errors.Is(err, runtime.ErrRoomNotFound) {
		t.Fatalf("missing room error = %v", err)
	}
	if _, err := eng.CompactRoom(ctx, roomID, "missing"); !errors.Is(err, runtime.ErrInvalidInput) {
		t.Fatalf("missing member error = %v", err)
	}
	empty, err := eng.CompactRoom(ctx, roomID, "")
	if err != nil || len(empty) != 1 || empty[0].Compacted || empty[0].Error != "" {
		t.Fatalf("no history result = %+v, err=%v", empty, err)
	}
	turn, _, err := rdb.Turns().CreateOrGetIdempotent(ctx, domain.Turn{
		RoomID: roomID, RequestID: "history", InputHash: "history", Status: domain.TurnStatusCompleted,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, content := range []string{"An old map.", "Let's use it."} {
		if _, err := rdb.Messages().Append(ctx, domain.Message{
			RoomID: roomID, TurnID: turn.ID, Role: domain.MessageRoleUser, Content: content, ObservedBy: []string{actorID},
		}); err != nil {
			t.Fatal(err)
		}
	}
	if _, ok := eng.Hub().StartTurn(roomID, "active"); !ok {
		t.Fatal("could not take the turn slot")
	}
	if _, err := eng.CompactRoom(ctx, roomID, actorID); !errors.Is(err, runtime.ErrRoomBusy) {
		t.Fatalf("compaction during turn error = %v", err)
	}
	eng.Hub().FinishTurn(roomID, "active")
	events, unsubscribe := eng.Events().Subscribe(roomID, 0)
	defer unsubscribe()
	type outcome struct {
		results []runtime.CompactMemberResult
		err     error
	}
	done := make(chan outcome, 1)
	go func() {
		results, err := eng.CompactRoom(ctx, roomID, actorID)
		done <- outcome{results, err}
	}()
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("manual compaction did not reach the summarizer")
	}
	if !eng.Hub().IsBusy(roomID) {
		t.Fatal("room should be busy during manual compaction")
	}
	if _, err := eng.CompactRoom(ctx, roomID, ""); !errors.Is(err, runtime.ErrRoomBusy) {
		t.Fatalf("overlapping compaction error = %v", err)
	}
	if _, err := eng.SubmitTurn(ctx, roomID, runtime.SubmitTurnRequest{RequestID: "busy", Text: "Hello"}); !errors.Is(err, runtime.ErrRoomBusy) {
		t.Fatalf("turn during manual compaction error = %v", err)
	}
	close(release)
	select {
	case got := <-done:
		if got.err != nil || len(got.results) != 1 || !got.results[0].Compacted || got.results[0].CompactedThroughSeq != 1 ||
			got.results[0].CharacterID != actorID || got.results[0].CharacterName != "Noa" || got.results[0].Error != "" {
			t.Fatalf("manual compaction outcome = %+v", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("manual compaction did not finish")
	}
	ev := waitForEvent(t, events, "room.compacted", time.Second)
	data := ev.Data.(map[string]any)
	if data["manual"] != true || data["character_id"] != actorID || data["compacted_through_seq"] != int64(1) || eng.Hub().IsBusy(roomID) {
		t.Fatalf("compaction event = %+v, room busy=%t", data, eng.Hub().IsBusy(roomID))
	}
	usage, err := rdb.Usage().Summarize(ctx, roomID)
	want := domain.UsageTotals{Calls: 2, PromptTokens: 20, CompletionTokens: 4, TotalTokens: 24, CachedTokens: 6, CacheWriteTokens: 8}
	if err != nil || usage.Totals != want || len(usage.ByCategory) != 1 || usage.ByCategory[0].Category != "compact" ||
		len(usage.ByModel) != 1 || usage.ByModel[0].Model != "mock/chat-1" {
		t.Fatalf("manual compaction usage = %+v, err=%v", usage, err)
	}
}

func TestPostCommitGoalUpdatePersistsAndPublishes(t *testing.T) {
	eng, rdb, roomID := newRuntimeFixture(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/models":
			_, _ = io.WriteString(w, `{"data":[{"id":"chat-1","context_length":32768}]}`)
		case "/v1/decisions":
			body, _ := io.ReadAll(r.Body)
			switch {
			case strings.Contains(string(body), `"goals_changed"`):
				_, _ = io.WriteString(w, `{"model":"dec-1","usage":{"input_tokens":5,"output_tokens":1},"answers":[{"name":"goals_changed","type":"choice","choice":"yes","confidence":1,"probabilities":[{"value":"yes","probability":1},{"value":"no","probability":0}]}]}`)
			case strings.Contains(string(body), `"needs_recall"`):
				_, _ = io.WriteString(w, `{"model":"dec-1","usage":{"input_tokens":5,"output_tokens":1},"answers":[{"name":"needs_recall","type":"predicate","probability":0}]}`)
			default:
				_, _ = io.WriteString(w, `{"model":"dec-1","usage":{"input_tokens":5,"output_tokens":1},"answers":[]}`)
			}
		case "/v1/chat/completions":
			body, _ := io.ReadAll(r.Body)
			if strings.Contains(string(body), `"stream":true`) {
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = io.WriteString(w, `data: {"choices":[{"delta":{"content":"I'll restore the old library."},"finish_reason":"stop"}]}`+"\n\ndata: [DONE]\n\n")
				return
			}
			text := "[]"
			if strings.Contains(string(body), "the character's own long-term and medium-term goals") {
				text = `[{"op":"add","horizon":"long","text":"Restore the old library"}]`
			}
			_, _ = fmt.Fprintf(w, `{"choices":[{"message":{"role":"assistant","content":%q}}],"usage":{"total_tokens":7}}`, text)
		default:
			http.NotFound(w, r)
		}
	}), nil, func(cfg *config.Config, baseURL string) {
		cfg.Decisions = decisions.Config{
			Providers:      []decisions.ProviderConfig{{ID: "d", Protocol: "openai", BaseURL: baseURL}},
			Models:         []decisions.ModelConfig{{ID: "d/dec-1", ProviderID: "d", Model: "dec-1"}},
			DefaultModelID: "d/dec-1",
		}
	})
	ctx := t.Context()
	events, unsubscribe := eng.Events().Subscribe(roomID, 0)
	defer unsubscribe()
	turn, err := eng.SubmitTurn(ctx, roomID, runtime.SubmitTurnRequest{RequestID: "goal", Text: "What will you do next?"})
	if err != nil {
		t.Fatal(err)
	}
	waitForEvent(t, events, "turn.completed", 5*time.Second)
	ev := waitForEvent(t, events, "actor.goals_updated", 5*time.Second)
	members, err := rdb.Rooms().ListMembers(ctx, roomID)
	if err != nil || len(members) != 1 {
		t.Fatalf("room members = %+v, err=%v", members, err)
	}
	state := members[0].ActorState
	data := ev.Data.(map[string]any)
	if state.GoalsRevision != 1 || len(state.Goals) != 1 || state.Goals[0].Text != "Restore the old library" ||
		data["goals_revision"] != int64(1) || data["turn_id"] != turn.Turn.ID || data["actor_id"] != members[0].CharacterID {
		t.Fatalf("goal state = %+v, event=%+v", state, data)
	}
	usage, err := rdb.Usage().Summarize(ctx, roomID)
	if err != nil || len(usage.ByCategory) != 2 || usage.ByCategory[0].Category != "goals" || usage.ByCategory[0].TotalTokens != 7 ||
		usage.ByCategory[1].Category != "memory" || usage.ByCategory[1].TotalTokens != 7 {
		t.Fatalf("post-commit usage = %+v, err=%v", usage, err)
	}
}

func TestBuildActorPromptFormatsCrossRoomRecalledItems(t *testing.T) {
	room := domain.Room{
		ID:              "r2",
		Title:           "Studio",
		PersonaID:       "p1",
		PersonaSnapshot: domain.Persona{ID: "p1", Name: "Player"},
	}
	member := domain.RoomMember{
		RoomID:            "r2",
		CharacterID:       "c1",
		CharacterSnapshot: domain.Character{ID: "c1", Name: "Hana"},
		Active:            true,
	}
	recalled := []memory.RecalledItem{
		{
			ID:         "m1",
			Kind:       "memory",
			RoomID:     "r1",
			RoomTitle:  "Harbor Cafe",
			OccurredAt: 1700000000000,
			Text:       "Remembered harbor note",
		},
		{
			ID:         "msg1",
			Kind:       "speech",
			RoomID:     "r1",
			RoomTitle:  "Harbor Cafe",
			AuthorName: "Player",
			OccurredAt: 1700000060000,
			Text:       "Check the espresso machine",
		},
	}

	prompt, err := runtime.BuildActorPrompt(room, member, recalled, nil, 4096)
	if err != nil {
		t.Fatal(err)
	}
	if len(prompt.Messages) < 2 {
		t.Fatalf("expected system messages, got %+v", prompt.Messages)
	}
	dyn := prompt.Messages[1].Content
	if !strings.Contains(dyn, "Room: Harbor Cafe] Remembered harbor note") {
		t.Fatalf("missing cross-room memory label in dynamic context: %s", dyn)
	}
	if !strings.Contains(dyn, "Room: Harbor Cafe | Player] Check the espresso machine") {
		t.Fatalf("missing cross-room speech label in dynamic context: %s", dyn)
	}
}

func TestOrphanRunningTurnRecoveryAndFencedToolRetry(t *testing.T) {
	var promptSawFence atomic.Bool
	eng, rdb, roomID := newRuntimeFixture(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			_, _ = io.WriteString(w, `{"object":"list","data":[{"id":"chat-1"}]}`)
		case "/v1/chat/completions":
			body, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(body), `"stream":true`) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"id":"r1","object":"chat.completion","model":"chat-1","choices":[{"index":0,"message":{"role":"assistant","content":"[]"},"finish_reason":"stop"}]}`)
				return
			}
			if strings.Contains(string(body), "interrupted by a server restart") {
				promptSawFence.Store(true)
			}
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, `data: {"id":"c1","object":"chat.completion.chunk","model":"chat-1","choices":[{"index":0,"delta":{"role":"assistant","content":"Resumed safely after restart."},"finish_reason":"stop"}]}`+"\n\n")
			_, _ = io.WriteString(w, "data: [DONE]\n\n")
		}
	}), nil)

	members, _ := rdb.Rooms().ListMembers(t.Context(), roomID)
	actorID := members[0].CharacterID
	room, _ := rdb.Rooms().Get(t.Context(), roomID)
	if _, _, err := rdb.Turns().CreateOrGetIdempotent(t.Context(), domain.Turn{
		ID:        "orphan-turn-1",
		RoomID:    roomID,
		RequestID: "orphan-req-1",
		InputHash: domain.HashInput("Run cleanup script.\x00"),
		Status:    domain.TurnStatusRunning,
	}); err != nil {
		t.Fatal(err)
	}
	msgUser, err := rdb.Messages().Append(t.Context(), domain.Message{
		RoomID:     roomID,
		TurnID:     "orphan-turn-1",
		Role:       domain.MessageRoleUser,
		AuthorID:   room.PersonaID,
		AuthorName: "Alex",
		Content:    "Run cleanup script.",
		ObservedBy: []string{room.PersonaID, actorID},
	})
	if err != nil {
		t.Fatal(err)
	}
	cpJSON, _ := json.Marshal(map[string]any{
		"user_message_id": msgUser.ID,
		"actor_id":        actorID,
		"phase":           "tool_loop",
		"remaining_calls": []map[string]any{{
			"id":   "call_orphan_1",
			"type": "function",
			"function": map[string]any{
				"name":      "run_command",
				"arguments": `{"command":"echo should-not-rerun"}`,
			},
		}},
		"tool_rounds": 1,
	})
	seededTurn, err := rdb.Turns().Get(t.Context(), "orphan-turn-1")
	if err != nil {
		t.Fatal(err)
	}
	seededTurn.CheckpointJSON = string(cpJSON)
	if err := rdb.Turns().Update(t.Context(), seededTurn); err != nil {
		t.Fatal(err)
	}
	if err := rdb.Tools().CreateInvocation(t.Context(), domain.ToolInvocation{
		ID:         "inv-orphan-1",
		TurnID:     "orphan-turn-1",
		RoomID:     roomID,
		ActorID:    actorID,
		CallID:     "call_orphan_1",
		ToolName:   "run_command",
		ToolSource: domain.ToolSourceBuiltin,
		ArgsJSON:   `{"command":"echo should-not-rerun"}`,
		GateMode:   domain.ApprovalBypass,
		Status:     domain.ToolStatusRunning,
		CreatedAt:  domain.NowMS(),
		UpdatedAt:  domain.NowMS(),
	}); err != nil {
		t.Fatal(err)
	}

	if err := eng.RecoverOrphanTurns(t.Context()); err != nil {
		t.Fatalf("RecoverOrphanTurns: %v", err)
	}

	recoveredTurn, err := rdb.Turns().Get(t.Context(), "orphan-turn-1")
	if err != nil {
		t.Fatal(err)
	}
	if recoveredTurn.Status != domain.TurnStatusFailed || recoveredTurn.ErrorCode != "interrupted" {
		t.Fatalf("expected failed/interrupted orphan turn, got %+v", recoveredTurn)
	}
	recoveredInv, err := rdb.Tools().GetInvocation(t.Context(), "inv-orphan-1")
	if err != nil || recoveredInv.Status != domain.ToolStatusFailed {
		t.Fatalf("expected fenced running invocation marked failed, got %+v err=%v", recoveredInv, err)
	}

	ch, unsub := eng.Events().Subscribe(roomID, 0)
	defer unsub()
	if _, err := eng.RetryTurn(t.Context(), roomID, recoveredTurn.ID); err != nil {
		t.Fatalf("RetryTurn on recovered turn: %v", err)
	}
	waitForEvent(t, ch, "turn.completed", 5*time.Second)

	if !promptSawFence.Load() {
		t.Fatal("expected retried prompt to receive interrupted tool notice instead of re-running remaining call")
	}
}
