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
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/snowmerak/q/v2/pkg/app/config"
	"github.com/snowmerak/q/v2/pkg/domain"
	llmprovider "github.com/snowmerak/q/v2/pkg/llm"
	"github.com/snowmerak/q/v2/pkg/llm/gateway"
	"github.com/snowmerak/q/v2/pkg/memory"
	"github.com/snowmerak/q/v2/pkg/runtime"
	"github.com/snowmerak/q/v2/pkg/storage"
	"github.com/snowmerak/q/v2/pkg/storage/blob/localfs"
	"github.com/snowmerak/q/v2/pkg/storage/rdb/sqlite"
	"github.com/snowmerak/q/v2/pkg/storage/search/blevehnsw"
	"github.com/snowmerak/q/v2/pkg/task"
)

func setupToolRuntime(
	t *testing.T,
	mode domain.ApprovalMode,
	upstream http.Handler,
) (*runtime.Engine, storage.RDBStore, string) {
	t.Helper()
	srv := httptest.NewServer(upstream)
	t.Cleanup(srv.Close)

	dir := t.TempDir()
	workDir := filepath.Join(dir, "workspace")
	_ = os.MkdirAll(workDir, 0o755)
	_ = os.WriteFile(filepath.Join(workDir, "hello.txt"), []byte("hello from workspace"), 0o644)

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

	blobs, err := localfs.Open(filepath.Join(dir, "blobs"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = blobs.Close() })

	cfg := config.Default()
	cfg.Tools.ApprovalMode = mode
	cfg.Tools.ToolOverrides = nil
	cfg.Tools.AllowedRoots = []string{workDir}
	cfg.LLM.Providers = []gateway.ProviderConfig{{
		ID: "mock", Type: "openai-compatible", Enabled: true, BaseURL: srv.URL + "/v1",
	}}
	cfg.LLM.Roles.ChatModel = "mock/chat-1"
	cfg.LLM.Roles.MemoryModel = "mock/chat-1"

	gw, err := gateway.NewContext(t.Context(), cfg.GatewayConfig())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = gw.Close() })

	persona, _ := rdb.Personas().Create(t.Context(), domain.Persona{Name: "Alex"})
	char, _ := rdb.Characters().Create(t.Context(), domain.Character{Name: "Noa"})
	room, _ := rdb.Rooms().Create(t.Context(), domain.Room{
		Title: "Workshop", Mode: domain.RoomModeDirect, PersonaID: persona.ID, PersonaSnapshot: persona,
	}, []domain.RoomMember{{
		CharacterID: char.ID, CharacterSnapshot: char, Active: true,
	}})

	commands := task.NewCommandManager(0)
	t.Cleanup(commands.Close)
	reg := task.NewRegistry(task.RegistryDeps{
		RDB:      rdb,
		Search:   idx,
		Loom:     task.NewLoomStore(rdb, blobs, 64<<20),
		Commands: commands,
	})
	eng := runtime.NewEngine(rdb, idx, staticProviders{snap: runtime.ProviderSnapshot{
		Config:  cfg,
		Gateway: gw,
	}}, nil)
	eng.SetTools(reg, dir)
	t.Cleanup(eng.Close)

	return eng, rdb, room.ID
}

func TestToolLoopBypassRequestApproveRejectAndAskUser(t *testing.T) {
	// 1. Bypass mode runs read_file and finishes with final bubble.
	var step atomic.Int32
	engBypass, _, roomBypass := setupToolRuntime(t, domain.ApprovalBypass, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			_, _ = io.WriteString(w, `{"object":"list","data":[{"id":"chat-1"}]}`)
		case "/v1/chat/completions":
			body, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(body), `"stream":true`) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"id":"r","object":"chat.completion","model":"chat-1","choices":[{"index":0,"message":{"role":"assistant","content":"[]"},"finish_reason":"stop"}]}`)
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			if step.Add(1) == 1 {
				_, _ = io.WriteString(w, `data: {"id":"c1","object":"chat.completion.chunk","model":"chat-1","choices":[{"index":0,"delta":{"role":"assistant","tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"read_file","arguments":"{\"path\":\"hello.txt\"}"}}]},"finish_reason":"tool_calls"}]}`+"\n\n")
				_, _ = io.WriteString(w, "data: [DONE]\n\n")
				return
			}
			if !strings.Contains(string(body), "hello from workspace") {
				t.Fatalf("expected tool result in second round prompt: %s", string(body))
			}
			_, _ = io.WriteString(w, `data: {"id":"c2","object":"chat.completion.chunk","model":"chat-1","choices":[{"index":0,"delta":{"role":"assistant","content":"Read hello from workspace cleanly."},"finish_reason":"stop"}]}`+"\n\n")
			_, _ = io.WriteString(w, "data: [DONE]\n\n")
		}
	}))

	chBypass, unsubBypass := engBypass.Events().Subscribe(roomBypass, 0)
	defer unsubBypass()
	if _, err := engBypass.SubmitTurn(t.Context(), roomBypass, runtime.SubmitTurnRequest{
		RequestID: "req-bypass", Text: "Read hello.txt",
	}); err != nil {
		t.Fatal(err)
	}
	waitForEvent(t, chBypass, "turn.completed", 5*time.Second)

	// 2. Request mode pauses at awaiting_approval, resumes on approve, rejects cleanly on reject.
	var reqRound atomic.Int32
	engReq, _, roomReq := setupToolRuntime(t, domain.ApprovalRequest, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			_, _ = io.WriteString(w, `{"object":"list","data":[{"id":"chat-1"}]}`)
		case "/v1/chat/completions":
			body, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(body), `"stream":true`) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"id":"r","object":"chat.completion","model":"chat-1","choices":[{"index":0,"message":{"role":"assistant","content":"[]"},"finish_reason":"stop"}]}`)
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			switch reqRound.Add(1) {
			case 1:
				_, _ = io.WriteString(w, `data: {"id":"c1","object":"chat.completion.chunk","model":"chat-1","choices":[{"index":0,"delta":{"role":"assistant","tool_calls":[{"index":0,"id":"call_a","type":"function","function":{"name":"read_file","arguments":"{\"path\":\"hello.txt\"}"}}]},"finish_reason":"tool_calls"}]}`+"\n\n")
			case 2:
				_, _ = io.WriteString(w, `data: {"id":"c2","object":"chat.completion.chunk","model":"chat-1","choices":[{"index":0,"delta":{"role":"assistant","tool_calls":[{"index":0,"id":"call_q","type":"function","function":{"name":"ask_to_user","arguments":"{\"prompt\":\"Confirm tone?\",\"choices\":[\"Formal\",\"Casual\"]}"}}]},"finish_reason":"tool_calls"}]}`+"\n\n")
			default:
				if !strings.Contains(string(body), "Casual") {
					t.Fatalf("expected user answer Casual in prompt: %s", string(body))
				}
				_, _ = io.WriteString(w, `data: {"id":"c3","object":"chat.completion.chunk","model":"chat-1","choices":[{"index":0,"delta":{"role":"assistant","content":"Done in casual tone!"},"finish_reason":"stop"}]}`+"\n\n")
			}
			_, _ = io.WriteString(w, "data: [DONE]\n\n")
		}
	}))

	chReq, unsubReq := engReq.Events().Subscribe(roomReq, 0)
	defer unsubReq()
	if _, err := engReq.SubmitTurn(t.Context(), roomReq, runtime.SubmitTurnRequest{
		RequestID: "req-approve-ask", Text: "Help me read hello.txt and reply.",
	}); err != nil {
		t.Fatal(err)
	}

	evApp := waitForEvent(t, chReq, "approval.required", 5*time.Second)
	inv := evApp.Data.(map[string]any)["invocation"].(domain.ToolInvocation)
	if _, err := engReq.ResolveApproval(t.Context(), roomReq, inv.ID, "approve", "looks safe"); err != nil {
		t.Fatalf("ResolveApproval: %v", err)
	}

	evQ := waitForEvent(t, chReq, "question.required", 5*time.Second)
	q := evQ.Data.(map[string]any)["question"].(domain.UserQuestion)
	if _, err := engReq.ResolveQuestion(t.Context(), roomReq, q.ID, "Casual"); err != nil {
		t.Fatalf("ResolveQuestion: %v", err)
	}
	evDone := waitForEvent(t, chReq, "turn.completed", 5*time.Second)
	var doneMap map[string]any
	rawDone, _ := json.Marshal(evDone.Data)
	_ = json.Unmarshal(rawDone, &doneMap)
	if doneMap["status"] != "completed" {
		t.Fatalf("expected completed, got %#v", doneMap)
	}

	// 3. Request mode reject sends rejection message cleanly to LLM and completes turn.
	var rejRound atomic.Int32
	engRej, _, roomRej := setupToolRuntime(t, domain.ApprovalRequest, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			_, _ = io.WriteString(w, `{"object":"list","data":[{"id":"chat-1"}]}`)
		case "/v1/chat/completions":
			body, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(body), `"stream":true`) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"id":"r","object":"chat.completion","model":"chat-1","choices":[{"index":0,"message":{"role":"assistant","content":"[]"},"finish_reason":"stop"}]}`)
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			if rejRound.Add(1) == 1 {
				_, _ = io.WriteString(w, `data: {"id":"c1","object":"chat.completion.chunk","model":"chat-1","choices":[{"index":0,"delta":{"role":"assistant","tool_calls":[{"index":0,"id":"call_r","type":"function","function":{"name":"read_file","arguments":"{\"path\":\"hello.txt\"}"}}]},"finish_reason":"tool_calls"}]}`+"\n\n")
			} else {
				if !strings.Contains(string(body), "rejected by user") {
					t.Fatalf("expected rejection text in resumed prompt: %s", string(body))
				}
				_, _ = io.WriteString(w, `data: {"id":"c2","object":"chat.completion.chunk","model":"chat-1","choices":[{"index":0,"delta":{"role":"assistant","content":"Understood, skipped reading the file."},"finish_reason":"stop"}]}`+"\n\n")
			}
			_, _ = io.WriteString(w, "data: [DONE]\n\n")
		}
	}))
	chRej, unsubRej := engRej.Events().Subscribe(roomRej, 0)
	defer unsubRej()
	if _, err := engRej.SubmitTurn(t.Context(), roomRej, runtime.SubmitTurnRequest{
		RequestID: "req-reject", Text: "Read hello.txt if allowed.",
	}); err != nil {
		t.Fatal(err)
	}
	evRejApp := waitForEvent(t, chRej, "approval.required", 5*time.Second)
	invRej := evRejApp.Data.(map[string]any)["invocation"].(domain.ToolInvocation)
	if _, err := engRej.ResolveApproval(t.Context(), roomRej, invRej.ID, "reject", "private file"); err != nil {
		t.Fatalf("ResolveApproval reject: %v", err)
	}
	waitForEvent(t, chRej, "turn.completed", 5*time.Second)
}

func TestCharacterToolAccessAtModelAndExecution(t *testing.T) {
	for _, test := range []struct {
		name     string
		approval domain.ApprovalMode
		group    bool
	}{
		{name: "allowed and blocked actors share a room", approval: domain.ApprovalBypass, group: true},
		{name: "revoked during approval", approval: domain.ApprovalRequest},
	} {
		t.Run(test.name, func(t *testing.T) {
			requests := make(chan llmprovider.ChatRequest, 4)
			var calls atomic.Int32
			eng, rdb, roomID := setupToolRuntime(t, test.approval, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/v1/models" {
					_, _ = io.WriteString(w, `{"data":[{"id":"chat-1"}]}`)
					return
				}
				var req struct {
					llmprovider.ChatRequest
					Stream bool `json:"stream"`
				}
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					t.Error(err)
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				if !req.Stream {
					_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"[]"}}]}`)
					return
				}
				select {
				case requests <- req.ChatRequest:
				default:
					t.Error("unexpected extra streaming request")
				}
				w.Header().Set("Content-Type", "text/event-stream")
				if req.Messages[len(req.Messages)-1].Role == llmprovider.RoleTool {
					_, _ = io.WriteString(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"Done\"},\"finish_reason\":\"stop\"}]}\n\n")
				} else {
					_, _ = fmt.Fprintf(w, `data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_%d","type":"function","function":{"name":"run_command","arguments":"{\"command\":\"echo tool-access-check\"}"}}]},"finish_reason":"tool_calls"}]}`+"\n\n", calls.Add(1))
				}
				_, _ = io.WriteString(w, "data: [DONE]\n\n")
			}))
			ctx := t.Context()
			room, err := rdb.Rooms().Get(ctx, roomID)
			if err != nil {
				t.Fatal(err)
			}
			members, err := rdb.Rooms().ListMembers(ctx, roomID)
			if err != nil || len(members) != 1 {
				t.Fatalf("list members: %v, %v", members, err)
			}
			allowed := members[0].CharacterSnapshot
			blockedID := allowed.ID
			if test.group {
				allowed.ToolAccess = &domain.CharacterToolAccess{Mode: domain.ToolAccessSelected, Tools: []string{"run_command"}}
				if _, err := rdb.Characters().Update(ctx, allowed); err != nil {
					t.Fatal(err)
				}
				blocked, err := rdb.Characters().Create(ctx, domain.Character{Name: "Iris"})
				if err != nil {
					t.Fatal(err)
				}
				blockedID = blocked.ID
				room.ID = ""
				room.Mode = domain.RoomModeGroup
				room.MaxTurnsPerInput = 2
				room, err = rdb.Rooms().Create(ctx, room, []domain.RoomMember{
					{CharacterID: allowed.ID, CharacterSnapshot: members[0].CharacterSnapshot, BaseSpeed: 60, Active: true},
					{CharacterID: blocked.ID, CharacterSnapshot: blocked, BaseSpeed: 50, Active: true},
				})
				if err != nil {
					t.Fatal(err)
				}
				// Both room snapshots still have the unrestricted policy.
				blocked.ToolAccess = &domain.CharacterToolAccess{Mode: domain.ToolAccessSelected}
				if _, err := rdb.Characters().Update(ctx, blocked); err != nil {
					t.Fatal(err)
				}
			}

			events, unsubscribe := eng.Events().Subscribe(room.ID, 0)
			defer unsubscribe()
			result, err := eng.SubmitTurn(ctx, room.ID, runtime.SubmitTurnRequest{RequestID: "tool-access", Text: "Check tool access"})
			if err != nil {
				t.Fatal(err)
			}
			var pausedID string
			if !test.group {
				pause := waitForEvent(t, events, "approval.required", 5*time.Second)
				inv := pause.Data.(map[string]any)["invocation"].(domain.ToolInvocation)
				pausedID = inv.ID
				allowed.ToolAccess = &domain.CharacterToolAccess{Mode: domain.ToolAccessSelected}
				if _, err := rdb.Characters().Update(ctx, allowed); err != nil {
					t.Fatal(err)
				}
				if _, err := eng.ResolveApproval(ctx, room.ID, inv.ID, "approve", "test stale approval"); err != nil {
					t.Fatal(err)
				}
			}

			started := 0
			timeout := time.After(5 * time.Second)
		waitTurn:
			for {
				select {
				case ev := <-events:
					switch ev.Type {
					case "turn.completed":
						break waitTurn
					case "tool.started":
						started++
					case "turn.failed", "approval.required":
						t.Fatalf("unexpected event: %v", ev)
					}
				case <-timeout:
					t.Fatal("turn did not complete")
				}
			}
			wantStarted := 0
			if test.group {
				wantStarted = 1
			}
			if started != wantStarted {
				t.Fatalf("started %d tools, want %d", started, wantStarted)
			}
			invs, err := rdb.Tools().ListInvocationsByTurn(ctx, result.Turn.ID)
			if err != nil || len(invs) != wantStarted+1 {
				t.Fatalf("invocations = %+v, err = %v", invs, err)
			}
			for _, inv := range invs {
				if inv.ActorID == blockedID {
					if inv.Status != domain.ToolStatusRejected || !strings.Contains(inv.ErrorMessage, "not allowed") || (pausedID != "" && pausedID != inv.ID) {
						t.Fatalf("blocked invocation: %+v", inv)
					}
				} else if inv.ActorID != allowed.ID || inv.Status != domain.ToolStatusCompleted || !strings.Contains(inv.ResultSummary, "command_id") {
					t.Fatalf("allowed invocation: %+v", inv)
				}
			}
			if len(requests) != 2*(wantStarted+1) {
				t.Fatalf("got %d model requests", len(requests))
			}
			first := <-requests
			if !slices.ContainsFunc(first.Tools, func(tool llmprovider.Tool) bool { return tool.Function.Name == "run_command" }) {
				t.Fatal("model did not receive the allowed tool")
			}
			if test.group {
				if len(first.Tools) != 1 {
					t.Fatalf("expected exactly one tool, got %d", len(first.Tools))
				}
				<-requests // Allowed actor's continuation.
				blocked := <-requests
				if len(blocked.Tools) != 0 {
					t.Fatalf("blocked actor received %d tools", len(blocked.Tools))
				}
			} else if len(first.Tools) <= 1 {
				t.Fatal("unrestricted character did not receive the full catalog")
			}
			rejected := <-requests
			last := rejected.Messages[len(rejected.Messages)-1]
			if len(rejected.Tools) != 0 || last.Role != llmprovider.RoleTool || !strings.Contains(last.Content, "not allowed") {
				t.Fatalf("model did not receive the rejection: %+v", last)
			}
		})
	}
}

func TestIdempotentSubmitWhileAwaitingApprovalOrUserDoesNotDuplicate(t *testing.T) {
	var round atomic.Int32
	eng, _, roomID := setupToolRuntime(t, domain.ApprovalRequest, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			_, _ = io.WriteString(w, `{"object":"list","data":[{"id":"chat-1"}]}`)
		case "/v1/chat/completions":
			body, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(body), `"stream":true`) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"id":"r","object":"chat.completion","model":"chat-1","choices":[{"index":0,"message":{"role":"assistant","content":"[]"},"finish_reason":"stop"}]}`)
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			switch round.Add(1) {
			case 1:
				_, _ = io.WriteString(w, `data: {"id":"c1","object":"chat.completion.chunk","model":"chat-1","choices":[{"index":0,"delta":{"role":"assistant","tool_calls":[{"index":0,"id":"call_a","type":"function","function":{"name":"read_file","arguments":"{\"path\":\"hello.txt\"}"}}]},"finish_reason":"tool_calls"}]}`+"\n\n")
			case 2:
				_, _ = io.WriteString(w, `data: {"id":"c2","object":"chat.completion.chunk","model":"chat-1","choices":[{"index":0,"delta":{"role":"assistant","tool_calls":[{"index":0,"id":"call_q","type":"function","function":{"name":"ask_to_user","arguments":"{\"prompt\":\"Continue?\",\"choices\":[\"Yes\",\"No\"]}"}}]},"finish_reason":"tool_calls"}]}`+"\n\n")
			default:
				_, _ = io.WriteString(w, `data: {"id":"c3","object":"chat.completion.chunk","model":"chat-1","choices":[{"index":0,"delta":{"role":"assistant","content":"All set."},"finish_reason":"stop"}]}`+"\n\n")
			}
			_, _ = io.WriteString(w, "data: [DONE]\n\n")
		}
	}))

	ch, unsub := eng.Events().Subscribe(roomID, 0)
	defer unsub()

	req := runtime.SubmitTurnRequest{RequestID: "req-dup-await", Text: "Inspect hello.txt"}
	res1, err := eng.SubmitTurn(t.Context(), roomID, req)
	if err != nil {
		t.Fatal(err)
	}
	evApp := waitForEvent(t, ch, "approval.required", 5*time.Second)
	inv := evApp.Data.(map[string]any)["invocation"].(domain.ToolInvocation)

	// Re-submit identical request_id while awaiting_approval: must return same turn without spawning another approval.
	res2, err := eng.SubmitTurn(t.Context(), roomID, req)
	if err != nil {
		t.Fatalf("duplicate SubmitTurn during awaiting_approval: %v", err)
	}
	if res2.Turn.ID != res1.Turn.ID || res2.Turn.Status != domain.TurnStatusAwaitingApproval {
		t.Fatalf("unexpected res2 = %+v", res2)
	}
	select {
	case ev := <-ch:
		if ev.Type == "approval.required" || ev.Type == "turn.started" {
			t.Fatalf("duplicate awaiting submission emitted spurious event %s", ev.Type)
		}
	case <-time.After(100 * time.Millisecond):
	}

	if _, err := eng.ResolveApproval(t.Context(), roomID, inv.ID, "approve", "ok"); err != nil {
		t.Fatal(err)
	}
	evQ := waitForEvent(t, ch, "question.required", 5*time.Second)
	q := evQ.Data.(map[string]any)["question"].(domain.UserQuestion)

	// Re-submit identical request_id while awaiting_user: must return same turn without duplicating question.
	res3, err := eng.SubmitTurn(t.Context(), roomID, req)
	if err != nil {
		t.Fatalf("duplicate SubmitTurn during awaiting_user: %v", err)
	}
	if res3.Turn.ID != res1.Turn.ID || res3.Turn.Status != domain.TurnStatusAwaitingUser {
		t.Fatalf("unexpected res3 = %+v", res3)
	}
	select {
	case ev := <-ch:
		if ev.Type == "question.required" || ev.Type == "turn.started" {
			t.Fatalf("duplicate awaiting_user submission emitted spurious event %s", ev.Type)
		}
	case <-time.After(100 * time.Millisecond):
	}

	if _, err := eng.ResolveQuestion(t.Context(), roomID, q.ID, "Yes"); err != nil {
		t.Fatal(err)
	}
	waitForEvent(t, ch, "turn.completed", 5*time.Second)
}

func TestResolveApprovalAndQuestionRejectSupersededTurn(t *testing.T) {
	for _, scenario := range []struct {
		name       string
		toolName   string
		arguments  string
		pauseEvent string
		status     domain.TurnStatus
	}{
		{
			name:       "approval",
			toolName:   "read_file",
			arguments:  `{"path":"hello.txt"}`,
			pauseEvent: "approval.required",
			status:     domain.TurnStatusAwaitingApproval,
		},
		{
			name:       "question",
			toolName:   "ask_to_user",
			arguments:  `{"prompt":"Continue?"}`,
			pauseEvent: "question.required",
			status:     domain.TurnStatusAwaitingUser,
		},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			var completions atomic.Int32
			memoryCall := make(chan struct{}, 1)
			eng, rdb, roomID := setupToolRuntime(t, domain.ApprovalRequest, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/v1/models":
					_, _ = io.WriteString(w, `{"object":"list","data":[{"id":"chat-1"}]}`)
				case "/v1/chat/completions":
					call := completions.Add(1)
					body, _ := io.ReadAll(r.Body)
					if !strings.Contains(string(body), `"stream":true`) {
						w.Header().Set("Content-Type", "application/json")
						_, _ = io.WriteString(w, `{"choices":[{"index":0,"message":{"role":"assistant","content":"[]"}}]}`)
						select {
						case memoryCall <- struct{}{}:
						default:
						}
						return
					}
					w.Header().Set("Content-Type", "text/event-stream")
					if call == 1 {
						_, _ = fmt.Fprintf(w, `data: {"choices":[{"index":0,"delta":{"role":"assistant","tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":%q,"arguments":%q}}]},"finish_reason":"tool_calls"}]}`+"\n\n", scenario.toolName, scenario.arguments)
					} else {
						_, _ = io.WriteString(w, `data: {"choices":[{"index":0,"delta":{"content":"Second turn reply"},"finish_reason":"stop"}]}`+"\n\n")
					}
					_, _ = io.WriteString(w, "data: [DONE]\n\n")
				default:
					http.NotFound(w, r)
				}
			}))

			ctx := t.Context()
			events, unsubscribe := eng.Events().Subscribe(roomID, 0)
			defer unsubscribe()
			first, err := eng.SubmitTurn(ctx, roomID, runtime.SubmitTurnRequest{RequestID: "turn-1", Text: "First prompt"})
			if err != nil {
				t.Fatal(err)
			}
			paused := waitForEvent(t, events, scenario.pauseEvent, 5*time.Second).Data.(map[string]any)
			turn, err := rdb.Turns().Get(ctx, first.Turn.ID)
			if err != nil {
				t.Fatal(err)
			}
			if turn.Status != scenario.status {
				t.Fatalf("first turn status = %s, want %s", turn.Status, scenario.status)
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

			cancelled, err := rdb.Turns().Get(ctx, turn.ID)
			if err != nil {
				t.Fatal(err)
			}
			if cancelled.Status != domain.TurnStatusCancelled || cancelled.ErrorCode != "superseded" || cancelled.CompletedAt == nil {
				t.Errorf("superseded turn = %+v, want a terminal cancellation", cancelled)
			}
			if _, err := eng.SubmitTurn(ctx, roomID, runtime.SubmitTurnRequest{RequestID: "turn-1", Text: "First prompt"}); !errors.Is(err, runtime.ErrTurnNotRetryable) {
				t.Errorf("SubmitTurn replay returned %v, want ErrTurnNotRetryable", err)
			}
			messagesBefore := countTurnMessages(t, rdb, roomID, turn.ID)
			callsBefore := completions.Load()
			switch scenario.name {
			case "approval":
				inv := paused["invocation"].(domain.ToolInvocation)
				if inv.TurnID != turn.ID || inv.Status != domain.ToolStatusPendingApproval {
					t.Fatalf("expected pending approval for first turn, got %+v", inv)
				}
				if _, err := eng.ResolveApproval(ctx, roomID, inv.ID, "approve", ""); !errors.Is(err, runtime.ErrNotAwaiting) {
					t.Errorf("ResolveApproval returned %v, want ErrNotAwaiting", err)
				}
				stored, err := rdb.Tools().GetInvocation(ctx, inv.ID)
				if err != nil {
					t.Fatal(err)
				}
				if stored.Status != domain.ToolStatusCancelled {
					t.Errorf("invocation status = %s, want %s", stored.Status, domain.ToolStatusCancelled)
				}
			case "question":
				q := paused["question"].(domain.UserQuestion)
				if q.TurnID != turn.ID || q.Status != domain.QuestionStatusPending {
					t.Fatalf("expected pending question for first turn, got %+v", q)
				}
				if _, err := eng.ResolveQuestion(ctx, roomID, q.ID, "answer"); !errors.Is(err, runtime.ErrNotAwaiting) {
					t.Errorf("ResolveQuestion returned %v, want ErrNotAwaiting", err)
				}
				stored, err := rdb.Tools().GetQuestion(ctx, q.ID)
				if err != nil {
					t.Fatal(err)
				}
				if stored.Status != domain.QuestionStatusCancelled {
					t.Errorf("question status = %s, want %s", stored.Status, domain.QuestionStatusCancelled)
				}
				invs, err := rdb.Tools().ListInvocationsByTurn(ctx, turn.ID)
				if err != nil {
					t.Fatal(err)
				}
				if len(invs) != 1 || invs[0].ToolName != "ask_to_user" || invs[0].Status != domain.ToolStatusCancelled {
					t.Errorf("question's tool invocations = %+v, want one cancelled ask_to_user", invs)
				}
			}
			eng.Close()
			if callsAfter := completions.Load(); callsAfter != callsBefore {
				t.Errorf("LLM calls increased from %d to %d after rejected resolution", callsBefore, callsAfter)
			}
			if messagesAfter := countTurnMessages(t, rdb, roomID, turn.ID); messagesAfter != messagesBefore {
				t.Errorf("message count under first turn changed from %d to %d after rejected resolution", messagesBefore, messagesAfter)
			}
		})
	}
}

func TestAppendOnlyPromptPrefixAndCompactionEpoch(t *testing.T) {
	type wireMsg struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	}
	type capturedReq struct {
		PromptCacheKey string    `json:"prompt_cache_key"`
		Messages       []wireMsg `json:"messages"`
	}

	reqCh := make(chan capturedReq, 16)
	var streamRound atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			_, _ = io.WriteString(w, `{"object":"list","data":[{"id":"chat-1"}]}`)
		case "/v1/chat/completions":
			body, _ := io.ReadAll(r.Body)
			var probe struct {
				Stream         bool      `json:"stream"`
				PromptCacheKey string    `json:"prompt_cache_key"`
				Messages       []wireMsg `json:"messages"`
			}
			_ = json.Unmarshal(body, &probe)
			if !probe.Stream {
				w.Header().Set("Content-Type", "application/json")
				if len(probe.Messages) > 0 && strings.Contains(probe.Messages[0].Content, "running memory summary") {
					_, _ = io.WriteString(w, `{"id":"sum1","object":"chat.completion","model":"chat-1","choices":[{"index":0,"message":{"role":"assistant","content":"Compacted epoch summary."},"finish_reason":"stop"}]}`)
					return
				}
				_, _ = io.WriteString(w, `{"id":"r","object":"chat.completion","model":"chat-1","choices":[{"index":0,"message":{"role":"assistant","content":"[]"},"finish_reason":"stop"}]}`)
				return
			}
			reqCh <- capturedReq{
				PromptCacheKey: probe.PromptCacheKey,
				Messages:       probe.Messages,
			}
			w.Header().Set("Content-Type", "text/event-stream")
			switch streamRound.Add(1) {
			case 1:
				_, _ = io.WriteString(w, `data: {"id":"c1","object":"chat.completion.chunk","model":"chat-1","choices":[{"index":0,"delta":{"role":"assistant","content":"Found amber beacon."},"finish_reason":"stop"}]}`+"\n\n")
			case 2:
				_, _ = io.WriteString(w, `data: {"id":"c2","object":"chat.completion.chunk","model":"chat-1","choices":[{"index":0,"delta":{"role":"assistant","tool_calls":[{"index":0,"id":"call_read","type":"function","function":{"name":"read_file","arguments":"{\"path\":\"hello.txt\"}"}}]},"finish_reason":"tool_calls"}]}`+"\n\n")
			case 3:
				_, _ = io.WriteString(w, `data: {"id":"c3","object":"chat.completion.chunk","model":"chat-1","choices":[{"index":0,"delta":{"role":"assistant","content":"Checked hello.txt and cobalt harbor."},"finish_reason":"stop"}]}`+"\n\n")
			default:
				_, _ = io.WriteString(w, `data: {"id":"c4","object":"chat.completion.chunk","model":"chat-1","choices":[{"index":0,"delta":{"role":"assistant","content":"Compacted epoch response."},"finish_reason":"stop"}]}`+"\n\n")
			}
			_, _ = io.WriteString(w, "data: [DONE]\n\n")
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	workDir1 := filepath.Join(dir, "w1")
	workDir2 := filepath.Join(dir, "w2")
	_ = os.MkdirAll(workDir1, 0o755)
	_ = os.MkdirAll(workDir2, 0o755)
	_ = os.WriteFile(filepath.Join(workDir2, "hello.txt"), []byte("hello from workspace"), 0o644)

	rdb, err := sqlite.Open(t.Context(), filepath.Join(dir, "q.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rdb.Close() }()
	idx, err := blevehnsw.Open(filepath.Join(dir, "index"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = idx.Close() }()
	blobs, _ := localfs.Open(filepath.Join(dir, "blobs"))
	defer func() { _ = blobs.Close() }()

	cfg := config.Default()
	cfg.Tools.ApprovalMode = domain.ApprovalBypass
	cfg.Tools.ToolOverrides = nil
	cfg.Tools.AllowedRoots = []string{workDir1, workDir2}
	cfg.LLM.Providers = []gateway.ProviderConfig{{
		ID: "mock", Type: "openai-compatible", Enabled: true, BaseURL: srv.URL + "/v1",
	}}
	cfg.LLM.Roles.ChatModel = "mock/chat-1"
	cfg.LLM.Roles.MemoryModel = "mock/chat-1"

	gw, err := gateway.NewContext(t.Context(), cfg.GatewayConfig())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = gw.Close() }()

	persona, _ := rdb.Personas().Create(t.Context(), domain.Persona{Name: "Alex"})
	char, _ := rdb.Characters().Create(t.Context(), domain.Character{
		Name:       "Noa",
		ModelPrefs: &domain.ModelPrefs{ContextWindowOverride: 450},
	})
	room, _ := rdb.Rooms().Create(t.Context(), domain.Room{
		Title: "Workshop", Mode: domain.RoomModeDirect, PersonaID: persona.ID, PersonaSnapshot: persona, WorkDir: workDir1,
	}, []domain.RoomMember{{
		CharacterID: char.ID, CharacterSnapshot: char, Active: true,
	}})

	seedTurn, _, _ := rdb.Turns().CreateOrGetIdempotent(t.Context(), domain.Turn{
		RoomID: room.ID, RequestID: "seed-mem", InputHash: "h", Status: domain.TurnStatusCompleted,
	})
	_ = rdb.Memories().CreateMemory(t.Context(), domain.Memory{
		ID: "mem-amber", RoomID: room.ID, OwnerID: char.ID, SourceTurnID: seedTurn.ID,
		Kind: domain.MemoryKindEpisodic, Content: "amber beacon sits on pier 3",
		ObservedBy: []string{char.ID}, OccurredAt: 1000, Status: domain.MemoryStatusActive, Revision: 1,
	})
	_ = idx.Upsert(t.Context(), storage.SearchDocument{
		ID: "mem-amber", EntityType: "memory", Scope: "room:" + room.ID, OwnerID: char.ID,
		ObservedBy: []string{char.ID}, Text: "amber beacon sits on pier 3", OccurredAt: 1000, Revision: 1,
	})

	reg := task.NewRegistry(task.RegistryDeps{RDB: rdb, Search: idx, Loom: task.NewLoomStore(rdb, blobs, 64<<20)})
	eng := runtime.NewEngine(rdb, idx, staticProviders{snap: runtime.ProviderSnapshot{
		Config:  cfg,
		Gateway: gw,
	}}, nil)
	eng.SetTools(reg, dir)
	defer eng.Close()

	ch, unsub := eng.Events().Subscribe(room.ID, 0)
	defer unsub()

	// Turn 1: establishes baseline prompt & cache key.
	if _, err := eng.SubmitTurn(t.Context(), room.ID, runtime.SubmitTurnRequest{
		RequestID: "req-ao-1",
		Text:      "amber beacon",
	}); err != nil {
		t.Fatal(err)
	}
	waitForEvent(t, ch, "turn.completed", 5*time.Second)
	r1 := <-reqCh

	// Mutate actor affect, values, room WorkDir, and add a new memory BEFORE Turn 2.
	room.WorkDir = workDir2
	room, err = rdb.Rooms().Update(t.Context(), room)
	if err != nil {
		t.Fatal(err)
	}
	mems, _ := rdb.Rooms().ListMembers(t.Context(), room.ID)
	mems[0].ActorState.Self.Valence = 75
	mems[0].ActorState.Values = []domain.CharacterValue{{ID: "val-1", Text: "Stay curious."}}
	if err := rdb.Rooms().UpsertMember(t.Context(), mems[0]); err != nil {
		t.Fatal(err)
	}
	_ = rdb.Memories().CreateMemory(t.Context(), domain.Memory{
		ID: "mem-cobalt", RoomID: room.ID, OwnerID: char.ID, SourceTurnID: seedTurn.ID,
		Kind: domain.MemoryKindEpisodic, Content: "cobalt harbor ledger is inside hello.txt",
		ObservedBy: []string{char.ID}, OccurredAt: 1500, Status: domain.MemoryStatusActive, Revision: 1,
	})
	_ = idx.Upsert(t.Context(), storage.SearchDocument{
		ID: "mem-cobalt", EntityType: "memory", Scope: "room:" + room.ID, OwnerID: char.ID,
		ObservedBy: []string{char.ID}, Text: "cobalt harbor ledger is inside hello.txt", OccurredAt: 1500, Revision: 1,
	})

	// Turn 2: runs read_file tool call (produces round 1 & round 2 requests).
	if _, err := eng.SubmitTurn(t.Context(), room.ID, runtime.SubmitTurnRequest{
		RequestID: "req-ao-2",
		Text:      "cobalt harbor ledger",
	}); err != nil {
		t.Fatal(err)
	}
	waitForEvent(t, ch, "turn.completed", 5*time.Second)
	r2 := <-reqCh
	r3 := <-reqCh

	// 1. Only one system message at index 0; byte-for-byte identical across Turn 1 & Turn 2 rounds.
	for idxReq, req := range []capturedReq{r1, r2, r3} {
		sysCount := 0
		for _, m := range req.Messages {
			if m.Role == "system" {
				sysCount++
			}
		}
		if sysCount != 1 || req.Messages[0].Role != "system" {
			t.Fatalf("request %d expected single system message at index 0, got %+v", idxReq, req.Messages)
		}
	}
	if r1.PromptCacheKey == "" || r1.PromptCacheKey != r2.PromptCacheKey || r2.PromptCacheKey != r3.PromptCacheKey {
		t.Fatalf("expected identical prompt_cache_key across Turn 1 and Turn 2 rounds, got %q / %q / %q", r1.PromptCacheKey, r2.PromptCacheKey, r3.PromptCacheKey)
	}

	// 2. Turn 1 entire prefix is byte-for-byte preserved in Turn 2 round 1 and Turn 2 round 2.
	if len(r2.Messages) <= len(r1.Messages) || len(r3.Messages) <= len(r2.Messages) {
		t.Fatalf("expected strictly growing append-only messages: r1=%d r2=%d r3=%d", len(r1.Messages), len(r2.Messages), len(r3.Messages))
	}
	for i := range r1.Messages {
		if r2.Messages[i] != r1.Messages[i] {
			t.Fatalf("r2 prefix diverged from r1 at msg[%d]:\nwant=%+v\ngot =%+v", i, r1.Messages[i], r2.Messages[i])
		}
		if r3.Messages[i] != r1.Messages[i] {
			t.Fatalf("r3 prefix diverged from r1 at msg[%d]:\nwant=%+v\ngot =%+v", i, r1.Messages[i], r3.Messages[i])
		}
	}
	for i := range r2.Messages {
		if r3.Messages[i] != r2.Messages[i] {
			t.Fatalf("r3 tool-round prefix diverged from r2 at msg[%d]:\nwant=%+v\ngot =%+v", i, r2.Messages[i], r3.Messages[i])
		}
	}

	// 3. Updated state + new recall appear only in Turn 2's appended turn_context, never mutating Turn 1.
	t2TurnCtx := r2.Messages[len(r2.Messages)-1].Content
	for _, needle := range []string{"<turn_context>", "valence=75", "Stay curious.", workDir2, "cobalt harbor ledger is inside hello.txt"} {
		if !strings.Contains(t2TurnCtx, needle) {
			t.Fatalf("expected Turn 2 turn_context to contain %q, got %q", needle, t2TurnCtx)
		}
	}

	// Turn 3: trigger 85% compaction and verify PromptCache epoch advances cleanly.
	if _, err := eng.SubmitTurn(t.Context(), room.ID, runtime.SubmitTurnRequest{
		RequestID: "req-ao-3",
		Text:      strings.Repeat("compaction filler entry ", 35),
	}); err != nil {
		t.Fatal(err)
	}
	waitForEvent(t, ch, "turn.completed", 5*time.Second)
	r4 := <-reqCh
	if r4.PromptCacheKey == "" || r4.PromptCacheKey == r1.PromptCacheKey {
		t.Fatalf("expected prompt_cache_key to advance to new compaction epoch, before=%q after=%q", r1.PromptCacheKey, r4.PromptCacheKey)
	}
	afterMems, _ := rdb.Rooms().ListMembers(t.Context(), room.ID)
	pc := afterMems[0].ActorState.PromptCache
	if afterMems[0].ActorState.CompactedThroughSeq == 0 || pc == nil || pc.EpochSeq != afterMems[0].ActorState.CompactedThroughSeq {
		t.Fatalf("expected PromptCache.EpochSeq synced to CompactedThroughSeq=%d, got %+v", afterMems[0].ActorState.CompactedThroughSeq, pc)
	}
	for _, inj := range pc.Injections {
		if inj.AfterSeq <= afterMems[0].ActorState.CompactedThroughSeq {
			t.Fatalf("expected compacted injections (<= %d) pruned, still found %+v", afterMems[0].ActorState.CompactedThroughSeq, inj)
		}
	}
}

func TestCharacterValuesSharedAcrossRoomsWithAppendOnlyDelta(t *testing.T) {
	type wireMessage struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	}
	requests := make(chan []wireMessage, 2)
	eng, rdb, fixtureRoomID := newRuntimeFixture(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			_, _ = io.WriteString(w, `{"object":"list","data":[{"id":"chat-1"}]}`)
		case "/v1/chat/completions":
			var request struct {
				Stream   bool          `json:"stream"`
				Messages []wireMessage `json:"messages"`
			}
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			if !request.Stream {
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"id":"r","object":"chat.completion","model":"chat-1","choices":[{"index":0,"message":{"role":"assistant","content":"[]"},"finish_reason":"stop"}]}`)
				return
			}
			requests <- request.Messages
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, `data: {"id":"c1","object":"chat.completion.chunk","model":"chat-1","choices":[{"index":0,"delta":{"role":"assistant","content":"Understood."},"finish_reason":"stop"}]}`+"\n\ndata: [DONE]\n\n")
		}
	}), nil)
	ctx := t.Context()
	fixtureRoom, err := rdb.Rooms().Get(ctx, fixtureRoomID)
	if err != nil {
		t.Fatal(err)
	}
	char, err := rdb.Characters().Create(ctx, domain.Character{Name: "Sora", InitialValues: []string{"Baseline Rule"}})
	if err != nil {
		t.Fatal(err)
	}
	createRoom := func(title string) domain.Room {
		t.Helper()
		room, err := rdb.Rooms().Create(ctx, domain.Room{
			Title: title, Mode: domain.RoomModeDirect,
			PersonaID: fixtureRoom.PersonaID, PersonaSnapshot: fixtureRoom.PersonaSnapshot,
		}, []domain.RoomMember{{CharacterID: char.ID, CharacterSnapshot: char, Active: true}})
		if err != nil {
			t.Fatal(err)
		}
		return room
	}
	createRoom("Room A")
	roomB := createRoom("Room B")
	events, unsub := eng.Events().Subscribe(roomB.ID, 0)
	defer unsub()
	runTurn := func(requestID, text string) []wireMessage {
		t.Helper()
		if _, err := eng.SubmitTurn(ctx, roomB.ID, runtime.SubmitTurnRequest{RequestID: requestID, Text: text}); err != nil {
			t.Fatal(err)
		}
		waitForEvent(t, events, "turn.completed", 5*time.Second)
		select {
		case messages := <-requests:
			return messages
		default:
			t.Fatal("no chat request captured")
			return nil
		}
	}
	first := runTurn("shared-values-1", "Hello.")
	if len(first) == 0 || first[0].Role != "system" || !strings.Contains(first[0].Content, "Baseline Rule") {
		t.Fatalf("expected a system prompt with the baseline value, got %+v", first)
	}
	updated, err := rdb.Characters().UpdateValues(ctx, char.ID, 1, append(char.Values, domain.CharacterValue{
		ID: "v-shared", Text: "Cross-Room Principle",
	}))
	if err != nil || updated.ValuesRevision != 2 {
		t.Fatalf("update values revision=%d err=%v", updated.ValuesRevision, err)
	}
	second := runTurn("shared-values-2", "Anything new?")
	if len(second) <= len(first) || second[0] != first[0] {
		t.Fatalf("expected the system prompt to stay identical with new messages appended, first=%+v second=%+v", first, second)
	}
	for _, msg := range second[len(first):] {
		if strings.Contains(msg.Content, "<turn_context>") && strings.Contains(msg.Content, "Updated Values:") && strings.Contains(msg.Content, "Cross-Room Principle") {
			return
		}
	}
	t.Fatalf("expected updated values in appended turn context, got %+v", second[len(first):])
}

func TestBuildActorPromptChecksCachedValuesBudget(t *testing.T) {
	const contextWindow = 400
	short := []domain.CharacterValue{{ID: "v-rule", Text: "Keep records."}}
	oversized := []domain.CharacterValue{{ID: "v-rule", Text: strings.Repeat("Keep detailed records. ", 100)}}
	for _, tc := range []struct {
		name    string
		cache   *domain.PromptCacheState
		wantErr error
	}{
		{
			name: "last emitted fits",
			cache: &domain.PromptCacheState{
				Baseline:    &domain.PromptSnapshotState{Values: oversized},
				LastEmitted: &domain.PromptSnapshotState{Values: short},
			},
		},
		{
			name: "last emitted exceeds budget",
			cache: &domain.PromptCacheState{
				Baseline:    &domain.PromptSnapshotState{Values: short},
				LastEmitted: &domain.PromptSnapshotState{Values: oversized},
			},
			wantErr: memory.ErrValuesTooLarge,
		},
		{
			name: "baseline fits without last emission",
			cache: &domain.PromptCacheState{
				Baseline: &domain.PromptSnapshotState{Values: short},
			},
		},
		{name: "no cache", wantErr: memory.ErrValuesTooLarge},
	} {
		t.Run(tc.name, func(t *testing.T) {
			member := domain.RoomMember{ActorState: domain.ActorState{
				Values: oversized, PromptCache: tc.cache,
			}}
			_, err := runtime.BuildActorPrompt(domain.Room{}, member, nil, nil, contextWindow)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("BuildActorPrompt error = %v, want %v", err, tc.wantErr)
			}
		})
	}
}

func TestCompactIfNeededDropsStaleTailStateDeltas(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/models":
			_, _ = io.WriteString(w, `{"object":"list","data":[{"id":"chat-1"}]}`)
		case "/v1/chat/completions":
			body, _ := io.ReadAll(r.Body)
			if strings.Contains(string(body), "running memory summary") {
				_, _ = io.WriteString(w, `{"id":"sum1","object":"chat.completion","model":"chat-1","choices":[{"index":0,"message":{"role":"assistant","content":"Merged summary after seq 2."},"finish_reason":"stop"}]}`)
				return
			}
			_, _ = io.WriteString(w, `{"id":"val1","object":"chat.completion","model":"chat-1","choices":[{"index":0,"message":{"role":"assistant","content":"[]"},"finish_reason":"stop"}]}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)

	dir := t.TempDir()
	rdb, err := sqlite.Open(t.Context(), filepath.Join(dir, "q.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rdb.Close() }()

	cfg := config.Default()
	cfg.LLM.Providers = []gateway.ProviderConfig{{
		ID: "mock", Type: "openai-compatible", Enabled: true, BaseURL: srv.URL + "/v1",
	}}
	cfg.LLM.Roles.ChatModel = "mock/chat-1"
	cfg.LLM.Roles.MemoryModel = "mock/chat-1"
	gw, err := gateway.NewContext(t.Context(), cfg.GatewayConfig())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = gw.Close() }()

	persona, _ := rdb.Personas().Create(t.Context(), domain.Persona{Name: "Alex"})
	char, _ := rdb.Characters().Create(t.Context(), domain.Character{Name: "Noa"})
	room, err := rdb.Rooms().Create(t.Context(), domain.Room{
		Title:           "Atelier",
		Mode:            domain.RoomModeDirect,
		PersonaID:       persona.ID,
		PersonaSnapshot: persona,
		WorkDir:         "/dir-c",
	}, []domain.RoomMember{{
		CharacterID:       char.ID,
		CharacterSnapshot: char,
		Active:            true,
		ActorState: domain.ActorState{
			Self: domain.ActorAffect{Valence: -10},
			PromptCache: &domain.PromptCacheState{
				EpochSeq: 0,
				Baseline: &domain.PromptSnapshotState{
					WorkDir: "/dir-a",
				},
				LastEmitted: &domain.PromptSnapshotState{
					Self:    domain.ActorAffect{Valence: 50},
					WorkDir: "/dir-b",
				},
				Injections: []domain.PromptInjection{{
					AfterSeq: 3,
					Content:  "Updated Internal Affect State: valence=50, activation=0, stressed=false\nUpdated Room Working Directory: /dir-b",
				}},
			},
		},
	}})
	if err != nil {
		t.Fatal(err)
	}

	turn, _, err := rdb.Turns().CreateOrGetIdempotent(t.Context(), domain.Turn{
		RoomID: room.ID, RequestID: "req-compact-stale", InputHash: "h1", Status: domain.TurnStatusCompleted,
	})
	if err != nil {
		t.Fatal(err)
	}
	longOld := strings.Repeat("archived conversation line ", 35)
	contents := []string{longOld, longOld, "kept turn 3", "latest turn 4"}
	var msgs []domain.Message
	for _, c := range contents {
		m, err := rdb.Messages().Append(t.Context(), domain.Message{
			RoomID:     room.ID,
			TurnID:     turn.ID,
			Role:       domain.MessageRoleUser,
			AuthorID:   persona.ID,
			AuthorName: "Alex",
			Content:    c,
			ObservedBy: []string{persona.ID, char.ID},
		})
		if err != nil {
			t.Fatal(err)
		}
		msgs = append(msgs, m)
	}

	mems, _ := rdb.Rooms().ListMembers(t.Context(), room.ID)
	models := runtime.ResolvedModels{
		ChatModel:     "mock/chat-1",
		MemoryModel:   "mock/chat-1",
		ContextWindow: 350,
	}
	updated, compacted, err := runtime.CompactIfNeeded(t.Context(), rdb, gw, room, mems[0], nil, msgs, models, turn.ID)
	if err != nil {
		t.Fatalf("CompactIfNeeded: %v", err)
	}
	if !compacted {
		t.Fatal("expected compaction to trigger")
	}
	if updated.ActorState.CompactedThroughSeq <= 0 || updated.ActorState.CompactedThroughSeq >= 3 {
		t.Fatalf("expected seq 3 to stay in kept tail with CompactedThroughSeq in [1,2], got %d", updated.ActorState.CompactedThroughSeq)
	}

	prepped, err := runtime.PrepareAppendOnlyContext(t.Context(), rdb, room, updated, nil, msgs)
	if err != nil {
		t.Fatalf("PrepareAppendOnlyContext: %v", err)
	}
	if prepped.ActorState.PromptCache == nil || len(prepped.ActorState.PromptCache.Injections) != 0 {
		t.Fatalf("expected stale tail injections cleared on compaction epoch, got %+v", prepped.ActorState.PromptCache)
	}

	assembled, err := runtime.BuildActorPrompt(room, prepped, nil, msgs, models.ContextWindow)
	if err != nil {
		t.Fatalf("BuildActorPrompt: %v", err)
	}
	if len(assembled.Messages) == 0 || !strings.Contains(assembled.Messages[0].Content, "/dir-c") || !strings.Contains(assembled.Messages[0].Content, "valence=-10") {
		t.Fatalf("expected baseline system prompt to contain latest state (/dir-c, valence=-10), got %+v", assembled.Messages)
	}
	for _, msg := range assembled.Messages[1:] {
		for _, stale := range []string{"/dir-b", "Updated Room Working Directory", "valence=50"} {
			if strings.Contains(msg.Content, stale) {
				t.Fatalf("stale pre-compaction state %q re-appeared in tail message: %q", stale, msg.Content)
			}
		}
	}
}

func TestCompactIfNeededAccountsForCurrentTurnRecalledItems(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/models":
			_, _ = io.WriteString(w, `{"object":"list","data":[{"id":"chat-1"}]}`)
		case "/v1/chat/completions":
			body, _ := io.ReadAll(r.Body)
			if strings.Contains(string(body), "running memory summary") {
				_, _ = io.WriteString(w, `{"id":"sum1","object":"chat.completion","model":"chat-1","choices":[{"index":0,"message":{"role":"assistant","content":"Concise summary."},"finish_reason":"stop"}]}`)
				return
			}
			_, _ = io.WriteString(w, `{"id":"val1","object":"chat.completion","model":"chat-1","choices":[{"index":0,"message":{"role":"assistant","content":"[]"},"finish_reason":"stop"}]}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)

	dir := t.TempDir()
	rdb, err := sqlite.Open(t.Context(), filepath.Join(dir, "q.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rdb.Close() }()

	cfg := config.Default()
	cfg.LLM.Providers = []gateway.ProviderConfig{{
		ID: "mock", Type: "openai-compatible", Enabled: true, BaseURL: srv.URL + "/v1",
	}}
	cfg.LLM.Roles.ChatModel = "mock/chat-1"
	cfg.LLM.Roles.MemoryModel = "mock/chat-1"
	gw, err := gateway.NewContext(t.Context(), cfg.GatewayConfig())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = gw.Close() }()

	persona, _ := rdb.Personas().Create(t.Context(), domain.Persona{Name: "Alex"})
	char, _ := rdb.Characters().Create(t.Context(), domain.Character{Name: "Noa"})
	room, err := rdb.Rooms().Create(t.Context(), domain.Room{
		Title:           "RecallCompact",
		Mode:            domain.RoomModeDirect,
		PersonaID:       persona.ID,
		PersonaSnapshot: persona,
	}, []domain.RoomMember{{
		CharacterID:       char.ID,
		CharacterSnapshot: char,
		Active:            true,
		ActorState: domain.ActorState{
			// Pre-existing PromptCache from an earlier turn puts usedPromptCache=true.
			PromptCache: &domain.PromptCacheState{
				EpochSeq:    0,
				Baseline:    &domain.PromptSnapshotState{},
				LastEmitted: &domain.PromptSnapshotState{},
			},
		},
	}})
	if err != nil {
		t.Fatal(err)
	}

	turn, _, _ := rdb.Turns().CreateOrGetIdempotent(t.Context(), domain.Turn{
		RoomID: room.ID, RequestID: "req-recall-compact", InputHash: "h1", Status: domain.TurnStatusCompleted,
	})
	oldText := strings.Repeat("older dialogue record ", 14)
	var msgs []domain.Message
	for _, c := range []string{oldText, oldText, "recent check"} {
		m, err := rdb.Messages().Append(t.Context(), domain.Message{
			RoomID:     room.ID,
			TurnID:     turn.ID,
			Role:       domain.MessageRoleUser,
			AuthorID:   persona.ID,
			AuthorName: "Alex",
			Content:    c,
			ObservedBy: []string{persona.ID, char.ID},
		})
		if err != nil {
			t.Fatal(err)
		}
		msgs = append(msgs, m)
	}

	recalled := []memory.RecalledItem{{
		ID:         "mem-big",
		Kind:       "memory",
		RoomTitle:  "RecallCompact",
		OccurredAt: 1700000000000,
		Text:       strings.Repeat("recalled archival fact ", 15),
	}}

	mems, _ := rdb.Rooms().ListMembers(t.Context(), room.ID)
	const contextWindow = 400
	threshold := int(float64(contextWindow) * 0.85) // 340

	withoutRecall, err := runtime.BuildActorPrompt(room, mems[0], nil, msgs, contextWindow)
	if err != nil {
		t.Fatal(err)
	}
	if withoutRecall.EstimatedInputTokens > threshold {
		t.Fatalf("test setup error: prompt without recalled (%d) must be <= threshold (%d)", withoutRecall.EstimatedInputTokens, threshold)
	}

	withRecall, err := runtime.BuildActorPrompt(room, mems[0], recalled, msgs, contextWindow)
	if err != nil {
		t.Fatal(err)
	}
	if withRecall.EstimatedInputTokens <= threshold {
		t.Fatalf("expected BuildActorPrompt with current-turn recalled to exceed threshold %d, got %d", threshold, withRecall.EstimatedInputTokens)
	}

	models := runtime.ResolvedModels{
		ChatModel:     "mock/chat-1",
		MemoryModel:   "mock/chat-1",
		ContextWindow: contextWindow,
	}
	updated, compacted, err := runtime.CompactIfNeeded(t.Context(), rdb, gw, room, mems[0], recalled, msgs, models, turn.ID)
	if err != nil {
		t.Fatalf("CompactIfNeeded: %v", err)
	}
	if !compacted || updated.ActorState.CompactedThroughSeq == 0 {
		t.Fatalf("expected CompactIfNeeded to compact when recalled pushes total (%d) above threshold (%d)", withRecall.EstimatedInputTokens, threshold)
	}

	prepped, err := runtime.PrepareAppendOnlyContext(t.Context(), rdb, room, updated, recalled, msgs)
	if err != nil {
		t.Fatal(err)
	}
	afterPrompt, err := runtime.BuildActorPrompt(room, prepped, recalled, msgs, contextWindow)
	if err != nil {
		t.Fatal(err)
	}
	if afterPrompt.EstimatedInputTokens >= withRecall.EstimatedInputTokens {
		t.Fatalf("expected compacted prompt tokens (%d) < uncompacted (%d)", afterPrompt.EstimatedInputTokens, withRecall.EstimatedInputTokens)
	}
}
