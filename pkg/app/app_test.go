package app_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"maps"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/snowmerak/q/v2/internal/fsutil"
	"github.com/snowmerak/q/v2/pkg/app"
	"github.com/snowmerak/q/v2/pkg/app/config"
	"github.com/snowmerak/q/v2/pkg/domain"
	"github.com/snowmerak/q/v2/pkg/llm/decisions"
	"github.com/snowmerak/q/v2/pkg/llm/gateway"
	"github.com/snowmerak/q/v2/pkg/runtime"
	"github.com/snowmerak/q/v2/pkg/storage/rdb/sqlite"
	"github.com/snowmerak/q/v2/web"
)

func TestAppLifecycleEndpointsAndSingleInstanceLock(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()

	a, err := app.Open(ctx, app.Options{DataDir: dataDir, ListenOverride: "127.0.0.1:0"})
	if err != nil {
		t.Fatalf("app.Open: %v", err)
	}
	defer func() { _ = a.Close(ctx) }()

	// Second Open on the same data directory must be rejected by instance.lock.
	if _, err := app.Open(ctx, app.Options{DataDir: dataDir}); !errors.Is(err, fsutil.ErrLocked) {
		t.Fatalf("expected fsutil.ErrLocked on duplicate Open, got %v", err)
	}

	h := a.Handler()

	// GET /api/v1/health
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/health", nil)
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("health status = %d body=%s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("X-Request-ID") == "" {
		t.Fatal("expected X-Request-ID response header")
	}

	// GET /api/v1/config
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/config", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("get config status = %d", rec.Code)
	}

	// PUT /api/v1/config
	cfg := config.Default()
	cfg.Tools.ApprovalMode = "request"
	body, _ := json.Marshal(cfg)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/api/v1/config", bytes.NewReader(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("put config status = %d body=%s", rec.Code, rec.Body.String())
	}

	// GET /api/v1/models and /api/v1/decisions/models
	for _, path := range []string{"/api/v1/models", "/api/v1/decisions/models"} {
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s status = %d body=%s", path, rec.Code, rec.Body.String())
		}
	}

	// Unmatched /api/ route returns JSON 404, not HTML.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/does-not-exist", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
	var errBody struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &errBody); err != nil || errBody.Error.Code != "not_found" {
		t.Fatalf("expected JSON not_found error, got %s", rec.Body.String())
	}
}

func TestCharacterToolAccessAPI(t *testing.T) {
	a, err := app.Open(t.Context(), app.Options{DataDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close(context.Background()) })
	h := a.Handler()
	request := func(method, path, body string, wantStatus int) []byte {
		t.Helper()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
		if rec.Code != wantStatus {
			t.Fatalf("%s %s: status %d, want %d, body=%s", method, path, rec.Code, wantStatus, rec.Body.String())
		}
		return rec.Body.Bytes()
	}
	type listedTool struct {
		Name   string            `json:"name"`
		Source domain.ToolSource `json:"source"`
	}
	var catalog struct {
		Items []listedTool `json:"items"`
	}
	if err := json.Unmarshal(request("GET", "/api/v1/tools", "", 200), &catalog); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"run_command", "search_files", "search_archive", "search_skills"} {
		if !slices.ContainsFunc(catalog.Items, func(tool listedTool) bool {
			return tool.Name == name && tool.Source == domain.ToolSourceBuiltin
		}) {
			t.Fatalf("tool catalog omitted %s", name)
		}
	}

	var ch domain.Character
	if err := json.Unmarshal(request("POST", "/api/v1/characters",
		`{"name":"Reader","tool_access":{"mode":"selected","tools":["read_file","mcp_disconnected_search"]}}`, 201), &ch); err != nil {
		t.Fatal(err)
	}
	path := "/api/v1/characters/" + ch.ID
	readCharacter := func() domain.Character {
		t.Helper()
		var stored domain.Character
		if err := json.Unmarshal(request("GET", path, "", 200), &stored); err != nil {
			t.Fatal(err)
		}
		return stored
	}
	request("PATCH", path, fmt.Sprintf(`{"expected_version":%d,"name":"Renamed"}`, ch.Version), 200)
	ch = readCharacter()
	if !ch.ToolAccess.Allows("read_file") || !ch.ToolAccess.Allows("mcp_disconnected_search") || ch.ToolAccess.Allows("run_command") {
		t.Fatalf("unexpected stored policy after unrelated edit: %+v", ch.ToolAccess)
	}
	request("PATCH", path, fmt.Sprintf(`{"expected_version":%d,"tool_access":{"mode":"invalid"}}`, ch.Version), 400)
	request("PATCH", path, fmt.Sprintf(`{"expected_version":%d,"tool_access":{"mode":"selected","tools":[]}}`, ch.Version), 200)
	ch = readCharacter()
	if ch.ToolAccess == nil || ch.ToolAccess.Mode != domain.ToolAccessSelected || ch.ToolAccess.Allows("read_file") {
		t.Fatalf("unexpected stored empty policy: %+v", ch.ToolAccess)
	}
	request("PATCH", path, fmt.Sprintf(`{"expected_version":%d,"tool_access":{"mode":"all"}}`, ch.Version), 200)
	if ch := readCharacter(); !ch.ToolAccess.Allows("run_command") {
		t.Fatalf("unexpected stored policy after switching to all: %+v", ch.ToolAccess)
	}
}

func TestModelsEndpointListsEnabledProviders(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		_, _ = io.WriteString(w, `{"data":[{"id":"chat"}]}`)
	}))
	defer upstream.Close()
	dataDir := t.TempDir()
	cfg := config.Default()
	cfg.LLM.Providers = []gateway.ProviderConfig{
		{ID: "http", Prefix: "cloud", Type: "openai-compatible", Enabled: true, BaseURL: upstream.URL + "/v1"},
		{ID: "agent", Type: "acp", Enabled: true, Models: []string{"default"},
			ACP: gateway.ACPConfig{Command: filepath.Join(dataDir, "missing-agent")}},
		{ID: "hidden", Type: "acp"},
	}
	cfg.LLM.Roles.ChatModel = "cloud/chat"
	if err := config.Save(filepath.Join(dataDir, "config.json"), cfg); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	a, err := app.Open(ctx, app.Options{DataDir: dataDir, ListenOverride: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = a.Close(ctx) }()

	rec := httptest.NewRecorder()
	a.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/models", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("models status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var got struct {
		Models []struct {
			ID string `json:"id"`
		} `json:"models"`
		DefaultRoles config.LLMRolesConfig `json:"default_roles"`
		Providers    []map[string]any      `json:"providers"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Models) != 2 || got.Models[0].ID != "agent/default" || got.Models[1].ID != "cloud/chat" ||
		got.DefaultRoles.ChatModel != "cloud/chat" {
		t.Fatalf("models/default roles = %+v / %+v", got.Models, got.DefaultRoles)
	}
	want := []map[string]any{
		{"id": "http", "prefix": "cloud", "type": "openai-compatible", "enabled": true},
		{"id": "agent", "prefix": "agent", "type": "acp", "enabled": true},
	}
	if !slices.EqualFunc(got.Providers, want, maps.Equal) {
		t.Fatalf("providers = %+v, want %+v", got.Providers, want)
	}
}

func TestModelCatalogsKeepAvailableProviders(t *testing.T) {
	const missingKey = "Q_TEST_MODEL_CATALOG_MISSING_KEY"
	t.Setenv(missingKey, "")
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/healthy/v1/models":
			_, _ = io.WriteString(w, `{"data":[{"id":"chat"}]}`)
		case "/other/v1/models":
			_, _ = io.WriteString(w, `{"data":[{"id":"other"}]}`)
		case "/decisions/v1/models":
			_, _ = io.WriteString(w, `{"data":[{"id":"other"},{"id":"reserved"}]}`)
		case "/offline/v1/models":
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(upstream.Close)
	cfg := config.Default()
	cfg.LLM.Providers = []gateway.ProviderConfig{
		{ID: "primary", Type: "openai-compatible", Enabled: true, BaseURL: upstream.URL + "/healthy/v1"},
		{ID: "missing-llm-key", Type: "openai-compatible", Enabled: true, BaseURL: upstream.URL + "/healthy/v1", APIKeyEnv: missingKey},
		{ID: "offline", Type: "openai-compatible", Enabled: true, BaseURL: upstream.URL + "/offline/v1"},
		{ID: "secondary", Type: "openai-compatible", Enabled: true, BaseURL: upstream.URL + "/other/v1"},
	}
	cfg.Decisions.Providers = []decisions.ProviderConfig{
		{ID: "missing-decisions-key", Protocol: "openai", BaseURL: upstream.URL + "/healthy/v1", APIKeyEnv: missingKey},
		{ID: "decider", Protocol: "openai", BaseURL: upstream.URL + "/decisions/v1"},
	}
	cfg.Decisions.Models = []decisions.ModelConfig{
		{ID: "decider/reserved", ProviderID: "missing-decisions-key", Model: "chat"},
	}
	dataDir := t.TempDir()
	if err := config.Save(filepath.Join(dataDir, config.FileName), cfg); err != nil {
		t.Fatal(err)
	}
	a, err := app.Open(t.Context(), app.Options{DataDir: dataDir})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close(context.Background()) })
	h := a.Handler()
	request := func(method, path string, body []byte) *httptest.ResponseRecorder {
		t.Helper()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), method, path, bytes.NewReader(body)))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s %s = %d: %s", method, path, rec.Code, rec.Body)
		}
		return rec
	}
	checkCatalog := func(path string, wantIDs []string) {
		t.Helper()
		var catalog struct {
			Models []struct{ ID string } `json:"models"`
		}
		if err := json.Unmarshal(request(http.MethodGet, path, nil).Body.Bytes(), &catalog); err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, m := range catalog.Models {
			ids = append(ids, m.ID)
		}
		if !slices.Equal(ids, wantIDs) {
			t.Fatalf("%s model IDs = %v, want %v", path, ids, wantIDs)
		}
	}
	checkCatalog("/api/v1/models", []string{"primary/chat", "secondary/other"})
	checkCatalog("/api/v1/decisions/models", []string{"decider/other"})
	snapshot := a.Snapshot()
	_, _, resolveErr := snapshot.Decisions.Resolve("decider/reserved")
	snapshot.Close()
	if !errors.Is(resolveErr, decisions.ErrUnknownModel) {
		t.Fatalf("unavailable static model should not resolve through a different provider: %v", resolveErr)
	}
	var health struct{ Reason string }
	if err := json.Unmarshal(request(http.MethodGet, "/api/v1/health", nil).Body.Bytes(), &health); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(health.Reason, "missing-llm-key") || !strings.Contains(health.Reason, "missing-decisions-key") {
		t.Fatalf("health should identify failed providers: %s", health.Reason)
	}

	cfg.LLM.Roles.ChatModel = "secondary/other"
	cfg.Decisions.DefaultModelID = "decider/other"
	body, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	request(http.MethodPut, "/api/v1/config", body)
	request(http.MethodPost, "/api/v1/models/refresh", nil)
	checkCatalog("/api/v1/models", []string{"primary/chat", "secondary/other"})
	checkCatalog("/api/v1/decisions/models", []string{"decider/other"})
	if current := a.CurrentConfig(); current.LLM.Roles.ChatModel != "secondary/other" || current.Decisions.DefaultModelID != "decider/other" {
		t.Fatalf("selected defaults were not saved: %q / %q", current.LLM.Roles.ChatModel, current.Decisions.DefaultModelID)
	}

	cfg.LLM.Providers[1].APIKeyEnv = ""
	cfg.Decisions.Providers[0].APIKeyEnv = ""
	body, err = json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	request(http.MethodPut, "/api/v1/config", body)
	checkCatalog("/api/v1/models", []string{"missing-llm-key/chat", "primary/chat", "secondary/other"})
	checkCatalog("/api/v1/decisions/models", []string{"decider/reserved", "missing-decisions-key/chat", "decider/other"})
}

func TestAppEndToEndRoomTurnsSSEMediaAndReindex(t *testing.T) {
	var holdStream atomic.Bool
	streamHeld := make(chan struct{}, 2)

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			_, _ = io.WriteString(w, `{"object":"list","data":[{"id":"m1","context_length":16384}]}`)
		case "/v1/chat/completions":
			body, _ := io.ReadAll(r.Body)
			var req struct {
				Stream bool `json:"stream"`
			}
			_ = json.Unmarshal(body, &req)
			if !req.Stream {
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"id":"r1","object":"chat.completion","model":"m1","choices":[{"index":0,"message":{"role":"assistant","content":"[]"},"finish_reason":"stop"}]}`)
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			flusher := w.(http.Flusher)
			if holdStream.Load() {
				_, _ = io.WriteString(w, "data: {\"id\":\"c1\",\"object\":\"chat.completion.chunk\",\"model\":\"m1\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"holding...\"}}]}\n\n")
				flusher.Flush()
				streamHeld <- struct{}{}
				<-r.Context().Done()
				return
			}
			_, _ = io.WriteString(w, "data: {\"id\":\"c1\",\"object\":\"chat.completion.chunk\",\"model\":\"m1\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"Hello from \"}}]}\n\n")
			_, _ = io.WriteString(w, "data: {\"id\":\"c1\",\"object\":\"chat.completion.chunk\",\"model\":\"m1\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"Hana!\"},\"finish_reason\":\"stop\"}]}\n\n")
			_, _ = io.WriteString(w, "data: [DONE]\n\n")
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()

	dataDir := t.TempDir()
	cfg := config.Default()
	cfg.LLM.Providers = []gateway.ProviderConfig{{
		ID:      "mock",
		Type:    "openai-compatible",
		Enabled: true,
		BaseURL: upstream.URL + "/v1",
	}}
	cfg.LLM.Roles.ChatModel = "mock/m1"
	cfg.LLM.Roles.MemoryModel = "mock/m1"
	if err := config.Save(filepath.Join(dataDir, config.FileName), cfg); err != nil {
		t.Fatal(err)
	}

	ctx := t.Context()
	a, err := app.Open(ctx, app.Options{DataDir: dataDir, ListenOverride: "127.0.0.1:0"})
	if err != nil {
		t.Fatalf("app.Open: %v", err)
	}
	defer func() { _ = a.Close(context.Background()) }()

	srv := httptest.NewServer(a.Handler())
	defer srv.Close()

	doJSON := func(method, path string, payload any, out any) int {
		var body io.Reader
		if payload != nil {
			b, err := json.Marshal(payload)
			if err != nil {
				t.Fatal(err)
			}
			body = bytes.NewReader(b)
		}
		req, err := http.NewRequestWithContext(ctx, method, srv.URL+path, body)
		if err != nil {
			t.Fatal(err)
		}
		if payload != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		defer func() { _ = resp.Body.Close() }()
		raw, _ := io.ReadAll(resp.Body)
		if out != nil && len(raw) > 0 {
			if err := json.Unmarshal(raw, out); err != nil {
				t.Fatalf("decode %s %s (%d): %v body=%s", method, path, resp.StatusCode, err, string(raw))
			}
		} else if resp.StatusCode >= 400 {
			t.Logf("%s %s -> %d body=%s", method, path, resp.StatusCode, string(raw))
		}
		return resp.StatusCode
	}

	// 1. Persona CRUD + optimistic locking 409
	var persona domain.Persona
	if code := doJSON(http.MethodPost, "/api/v1/personas", map[string]any{"name": "Kai", "is_default": true}, &persona); code != http.StatusCreated {
		t.Fatalf("create persona = %d", code)
	}
	if code := doJSON(http.MethodPatch, "/api/v1/personas/"+persona.ID, map[string]any{"expected_version": 99, "name": "Conflict"}, nil); code != http.StatusConflict {
		t.Fatalf("expected 409 on stale persona version (id=%q), got %d", persona.ID, code)
	}
	if code := doJSON(http.MethodPatch, "/api/v1/personas/"+persona.ID, map[string]any{"expected_version": persona.Version, "name": "Kai Updated"}, &persona); code != http.StatusOK || persona.Version != 2 {
		t.Fatalf("patch persona = %d v=%d", code, persona.Version)
	}

	// 2. Character CRUD + optimistic locking 409
	var char domain.Character
	if code := doJSON(http.MethodPost, "/api/v1/characters", map[string]any{
		"name":           "Hana",
		"personality":    "Warm cafe owner",
		"initial_values": []string{"Greet guests kindly."},
	}, &char); code != http.StatusCreated {
		t.Fatalf("create char = %d", code)
	}
	if code := doJSON(http.MethodPatch, "/api/v1/characters/"+char.ID, map[string]any{"expected_version": 99, "name": "Conflict"}, nil); code != http.StatusConflict {
		t.Fatalf("expected 409 on stale char version, got %d", code)
	}

	// 3. Create Room
	var roomDetail struct {
		Room    domain.Room         `json:"room"`
		Members []domain.RoomMember `json:"members"`
	}
	if code := doJSON(http.MethodPost, "/api/v1/rooms", map[string]any{
		"title":         "Cafe",
		"mode":          "direct",
		"persona_id":    persona.ID,
		"character_ids": []string{char.ID},
	}, &roomDetail); code != http.StatusCreated {
		t.Fatalf("create room = %d", code)
	}

	// 4. Open SSE stream and submit turn
	sseCtx, cancelSSE := context.WithCancel(ctx)
	defer cancelSSE()
	sseReq, _ := http.NewRequestWithContext(sseCtx, http.MethodGet, srv.URL+"/api/v1/rooms/"+roomDetail.Room.ID+"/stream", nil)
	sseResp, err := http.DefaultClient.Do(sseReq)
	if err != nil {
		t.Fatalf("open SSE: %v", err)
	}
	defer func() { _ = sseResp.Body.Close() }()
	if sseResp.StatusCode != http.StatusOK || !strings.HasPrefix(sseResp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("unexpected SSE headers status=%d ct=%q", sseResp.StatusCode, sseResp.Header.Get("Content-Type"))
	}

	eventsCh := make(chan string, 32)
	var sseWG sync.WaitGroup
	sseWG.Add(1)
	go func() {
		defer sseWG.Done()
		scanner := bufio.NewScanner(sseResp.Body)
		for scanner.Scan() {
			line := scanner.Text()
			if strings.HasPrefix(line, "event: ") {
				eventsCh <- strings.TrimPrefix(line, "event: ")
			}
		}
	}()

	var turnResp map[string]any
	if code := doJSON(http.MethodPost, "/api/v1/rooms/"+roomDetail.Room.ID+"/turns", map[string]any{
		"request_id": "turn-req-1",
		"text":       "Good morning, Hana!",
	}, &turnResp); code != http.StatusAccepted {
		t.Fatalf("submit turn = %d body=%v", code, turnResp)
	}

	seenCompleted := false
	deadline := time.After(5 * time.Second)
	for !seenCompleted {
		select {
		case ev := <-eventsCh:
			if ev == "turn.completed" {
				seenCompleted = true
			}
		case <-deadline:
			t.Fatal("timed out waiting for SSE turn.completed")
		}
	}

	// Idempotency checks
	if code := doJSON(http.MethodPost, "/api/v1/rooms/"+roomDetail.Room.ID+"/turns", map[string]any{
		"request_id": "turn-req-1",
		"text":       "Good morning, Hana!",
	}, &turnResp); code != http.StatusOK {
		t.Fatalf("idempotent completed turn = %d, want 200", code)
	}
	if code := doJSON(http.MethodPost, "/api/v1/rooms/"+roomDetail.Room.ID+"/turns", map[string]any{
		"request_id": "turn-req-1",
		"text":       "Changed text!",
	}, nil); code != http.StatusConflict {
		t.Fatalf("idempotency mismatch = %d, want 409", code)
	}

	// Verify persisted messages
	var msgList struct {
		Items []domain.Message `json:"items"`
	}
	if code := doJSON(http.MethodGet, "/api/v1/rooms/"+roomDetail.Room.ID+"/messages?limit=10", nil, &msgList); code != http.StatusOK || len(msgList.Items) != 2 {
		t.Fatalf("list messages = %d len=%d", code, len(msgList.Items))
	}
	if msgList.Items[1].Content != "Hello from Hana!" {
		t.Fatalf("reply = %q", msgList.Items[1].Content)
	}

	// Verify memories endpoint
	if code := doJSON(http.MethodGet, "/api/v1/rooms/"+roomDetail.Room.ID+"/memories", nil, nil); code != http.StatusOK {
		t.Fatalf("room memories = %d", code)
	}

	// 5. Intercept Stop over HTTP
	holdStream.Store(true)
	if code := doJSON(http.MethodPost, "/api/v1/rooms/"+roomDetail.Room.ID+"/turns", map[string]any{
		"request_id": "turn-req-stop",
		"text":       "Wait...",
	}, nil); code != http.StatusAccepted {
		t.Fatalf("submit stoppable turn = %d", code)
	}
	<-streamHeld
	var interceptResp map[string]any
	if code := doJSON(http.MethodPost, "/api/v1/rooms/"+roomDetail.Room.ID+"/intercept", map[string]any{"text": ""}, &interceptResp); code != http.StatusAccepted || interceptResp["accepted"] != true {
		t.Fatalf("intercept stop = %d %v", code, interceptResp)
	}
	seenStopDone := false
	deadline = time.After(5 * time.Second)
	for !seenStopDone {
		select {
		case ev := <-eventsCh:
			if ev == "turn.completed" {
				seenStopDone = true
			}
		case <-deadline:
			t.Fatal("timed out waiting for turn.completed after stop")
		}
	}
	cancelSSE()
	sseWG.Wait()

	// 6. Media Upload, Binary Fetch, and Artifact Range Read
	var mpBuf bytes.Buffer
	mpWriter := multipart.NewWriter(&mpBuf)
	part, err := mpWriter.CreateFormFile("file", "note.txt")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write([]byte("0123456789ABCDEF"))
	_ = mpWriter.Close()

	upReq, _ := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL+"/api/v1/media", &mpBuf)
	upReq.Header.Set("Content-Type", mpWriter.FormDataContentType())
	upResp, err := http.DefaultClient.Do(upReq)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = upResp.Body.Close() }()
	if upResp.StatusCode != http.StatusCreated {
		t.Fatalf("upload media = %d", upResp.StatusCode)
	}
	var uploaded struct {
		ArtifactID string `json:"artifact_id"`
		URL        string `json:"url"`
	}
	_ = json.NewDecoder(upResp.Body).Decode(&uploaded)

	dlResp, err := http.Get(srv.URL + uploaded.URL)
	if err != nil {
		t.Fatal(err)
	}
	dlBytes, readErr := io.ReadAll(dlResp.Body)
	if err := errors.Join(readErr, dlResp.Body.Close()); err != nil {
		t.Fatal(err)
	}
	if string(dlBytes) != "0123456789ABCDEF" {
		t.Fatalf("downloaded media = %q", string(dlBytes))
	}

	var rangeResp struct {
		Content   string `json:"content"`
		Truncated bool   `json:"truncated"`
	}
	if code := doJSON(http.MethodGet, "/api/v1/artifacts/"+uploaded.ArtifactID+"?offset=4&limit=6", nil, &rangeResp); code != http.StatusOK || rangeResp.Content != "456789" || !rangeResp.Truncated {
		t.Fatalf("artifact range = %d %+v", code, rangeResp)
	}

	// 7. Reindex endpoint
	var reindexResp map[string]any
	if code := doJSON(http.MethodPost, "/api/v1/storage/reindex", nil, &reindexResp); code != http.StatusAccepted || reindexResp["job_id"] == "" {
		t.Fatalf("reindex = %d %v", code, reindexResp)
	}

	// 8. Knowledge CRUD & Search + Skills list
	var kDoc struct {
		ID       string `json:"id"`
		Revision int64  `json:"revision"`
	}
	if code := doJSON(http.MethodPost, "/api/v1/knowledge", map[string]any{
		"scope":   "global",
		"title":   "Protocol Note",
		"content": "Always verify harbor coordinates twice.",
	}, &kDoc); code != http.StatusCreated || kDoc.Revision != 1 {
		t.Fatalf("create knowledge = %d rev=%d", code, kDoc.Revision)
	}
	if code := doJSON(http.MethodPatch, "/api/v1/knowledge/"+kDoc.ID, map[string]any{
		"expected_revision": kDoc.Revision,
		"content":           "Updated harbor coordinate checklist.",
	}, &kDoc); code != http.StatusOK || kDoc.Revision != 2 {
		t.Fatalf("patch knowledge = %d rev=%d", code, kDoc.Revision)
	}
	if code := doJSON(http.MethodGet, "/api/v1/knowledge", nil, nil); code != http.StatusOK {
		t.Fatalf("list knowledge = %d", code)
	}
	if code := doJSON(http.MethodPost, "/api/v1/knowledge/search", map[string]any{"query": "checklist"}, nil); code != http.StatusOK {
		t.Fatalf("search knowledge = %d", code)
	}
	if code := doJSON(http.MethodDelete, "/api/v1/knowledge/"+kDoc.ID, nil, nil); code != http.StatusNoContent {
		t.Fatalf("delete knowledge = %d", code)
	}
	if code := doJSON(http.MethodGet, "/api/v1/skills", nil, nil); code != http.StatusOK {
		t.Fatalf("list skills = %d", code)
	}
}

func TestEmbeddedSPAServingAndAPI404Isolation(t *testing.T) {
	ctx := t.Context()
	a, err := app.Open(ctx, app.Options{DataDir: t.TempDir(), ListenOverride: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = a.Close(context.Background()) }()

	h := a.Handler()

	// Unmatched /api/ path must always return JSON 404.
	apiRec := httptest.NewRecorder()
	h.ServeHTTP(apiRec, httptest.NewRequest(http.MethodGet, "/api/v1/unknown-route", nil))
	if apiRec.Code != http.StatusNotFound || !strings.Contains(apiRec.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("unexpected /api 404 response: status=%d ct=%q body=%s", apiRec.Code, apiRec.Header().Get("Content-Type"), apiRec.Body.String())
	}

	if _, ok := web.DistFS(); ok {
		for _, p := range []string{"/", "/rooms/demo"} {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
			if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `<div id="root">`) {
				t.Fatalf("SPA route %s failed: status=%d body=%s", p, rec.Code, rec.Body.String())
			}
		}
	}
}

func TestExtendedStorageDriversWiring(t *testing.T) {
	var (
		mu      sync.Mutex
		indices = make(map[string]map[string]map[string]any)
		aliases = make(map[string][]string)
		objects = make(map[string][]byte)
	)
	osSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		defer mu.Unlock()
		switch {
		case strings.HasPrefix(r.URL.Path, "/_alias/"):
			alias := strings.TrimPrefix(r.URL.Path, "/_alias/")
			targets := aliases[alias]
			if len(targets) == 0 {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			resp := map[string]any{}
			for _, idx := range targets {
				resp[idx] = map[string]any{"aliases": map[string]any{alias: map[string]any{}}}
			}
			_ = json.NewEncoder(w).Encode(resp)
		case r.URL.Path == "/_aliases":
			var req struct {
				Actions []map[string]struct {
					Index string `json:"index"`
					Alias string `json:"alias"`
				} `json:"actions"`
			}
			_ = json.Unmarshal(body, &req)
			for _, act := range req.Actions {
				if add, ok := act["add"]; ok {
					aliases[add.Alias] = append(aliases[add.Alias], add.Index)
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"acknowledged": true})
		case strings.HasSuffix(r.URL.Path, "/_count"):
			_ = json.NewEncoder(w).Encode(map[string]any{"count": 0})
		case r.URL.Path == "/_bulk":
			_ = json.NewEncoder(w).Encode(map[string]any{"errors": false})
		case strings.HasSuffix(r.URL.Path, "/_search"):
			_ = json.NewEncoder(w).Encode(map[string]any{"hits": map[string]any{"hits": []any{}}})
		case r.Method == http.MethodPut:
			idxName := strings.TrimPrefix(r.URL.Path, "/")
			if indices[idxName] == nil {
				indices[idxName] = map[string]map[string]any{}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"acknowledged": true})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer osSrv.Close()

	s3Srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimPrefix(r.URL.Path, "/")
		mu.Lock()
		defer mu.Unlock()
		switch r.Method {
		case http.MethodPut:
			data, _ := io.ReadAll(r.Body)
			objects[key] = data
			w.WriteHeader(http.StatusOK)
		case http.MethodGet:
			data, ok := objects[key]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_, _ = w.Write(data)
		case http.MethodDelete:
			delete(objects, key)
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	defer s3Srv.Close()

	t.Setenv("Q_TEST_S3_AK", "test-ak")
	t.Setenv("Q_TEST_S3_SK", "test-sk")

	dataDir := t.TempDir()
	cfg := config.Default()
	cfg.Storage.Search.Driver = "opensearch"
	cfg.Storage.Search.OpenSearch.Endpoint = osSrv.URL
	cfg.Storage.Search.OpenSearch.IndexPrefix = "q_app_test"
	cfg.Storage.Blob.Driver = "s3"
	cfg.Storage.Blob.S3.Endpoint = s3Srv.URL
	cfg.Storage.Blob.S3.Bucket = "q-media"
	cfg.Storage.Blob.S3.Region = "us-east-1"
	cfg.Storage.Blob.S3.AccessKeyEnv = "Q_TEST_S3_AK"
	cfg.Storage.Blob.S3.SecretKeyEnv = "Q_TEST_S3_SK"

	rawCfg, _ := json.MarshalIndent(cfg, "", "  ")
	if err := writeTestFile(filepath.Join(dataDir, "config.json"), rawCfg); err != nil {
		t.Fatal(err)
	}

	ctx := t.Context()
	a, err := app.Open(ctx, app.Options{DataDir: dataDir, ListenOverride: "127.0.0.1:0"})
	if err != nil {
		t.Fatalf("app.Open with opensearch+s3: %v", err)
	}
	defer func() { _ = a.Close(context.Background()) }()

	h := a.Handler()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/health", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("health = %d body=%s", rec.Code, rec.Body.String())
	}

	// Upload media through S3 blob driver.
	var bodyBuf bytes.Buffer
	mw := multipart.NewWriter(&bodyBuf)
	fw, _ := mw.CreateFormFile("file", "note.txt")
	_, _ = fw.Write([]byte("s3-media-payload"))
	_ = mw.Close()
	upReq := httptest.NewRequest(http.MethodPost, "/api/v1/media", &bodyBuf)
	upReq.Header.Set("Content-Type", mw.FormDataContentType())
	upRec := httptest.NewRecorder()
	h.ServeHTTP(upRec, upReq)
	if upRec.Code != http.StatusCreated {
		t.Fatalf("media upload via s3 = %d body=%s", upRec.Code, upRec.Body.String())
	}
	if len(objects) == 0 {
		t.Fatal("expected object uploaded to mock S3 server")
	}
}

func writeTestFile(path string, data []byte) error {
	return os.WriteFile(path, data, 0o600)
}

func TestAppStartAsyncLoopbackHealth(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	a, err := app.Open(ctx, app.Options{DataDir: t.TempDir(), ListenOverride: "127.0.0.1:0"})
	if err != nil {
		t.Fatalf("app.Open: %v", err)
	}
	defer func() { _ = a.Close(context.Background()) }()

	addr, errCh, err := a.StartAsync(ctx)
	if err != nil {
		t.Fatalf("StartAsync: %v", err)
	}
	if !strings.Contains(addr, ":") || strings.HasSuffix(addr, ":0") {
		t.Fatalf("expected resolved port in addr, got %q", addr)
	}

	resp, err := http.Get("http://" + addr + "/api/v1/health")
	if err != nil {
		t.Fatalf("GET health: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("health status = %d", resp.StatusCode)
	}

	cancel()
	select {
	case serveErr := <-errCh:
		if serveErr != nil {
			t.Fatalf("unexpected serve err on cancel: %v", serveErr)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for StartAsync shutdown")
	}
}

func TestLoomStatsGCAndConfigHotReloadEndpoints(t *testing.T) {
	ctx := t.Context()
	a, err := app.Open(ctx, app.Options{DataDir: t.TempDir(), ListenOverride: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = a.Close(context.Background()) }()

	h := a.Handler()

	// Seed one Loom artifact directly and verify /api/v1/storage/loom/stats.
	// Using a fresh room media upload vs LoomStats: stats must ignore media artifacts.
	var statsBefore struct {
		Artifacts       int   `json:"artifacts"`
		Blobs           int   `json:"blobs"`
		Bytes           int64 `json:"bytes"`
		MaxStoreBytes   int64 `json:"max_store_bytes"`
		PinnedArtifacts int   `json:"pinned_artifacts"`
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/storage/loom/stats", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET loom stats = %d body=%s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &statsBefore); err != nil {
		t.Fatal(err)
	}
	if statsBefore.MaxStoreBytes != 256<<20 {
		t.Fatalf("expected default MaxStoreBytes=256MiB, got %d", statsBefore.MaxStoreBytes)
	}

	// Dry-run GC endpoint accepts JSON body.
	gcReq := httptest.NewRequest(http.MethodPost, "/api/v1/storage/loom/gc", strings.NewReader(`{"dry_run":true}`))
	gcReq.Header.Set("Content-Type", "application/json")
	gcRec := httptest.NewRecorder()
	h.ServeHTTP(gcRec, gcReq)
	if gcRec.Code != http.StatusOK {
		t.Fatalf("POST loom gc dry_run = %d body=%s", gcRec.Code, gcRec.Body.String())
	}
	var gcRes struct {
		DryRun bool `json:"dry_run"`
	}
	if err := json.Unmarshal(gcRec.Body.Bytes(), &gcRes); err != nil || !gcRes.DryRun {
		t.Fatalf("unexpected dry_run response: %s err=%v", gcRec.Body.String(), err)
	}

	// PUT /api/v1/config updating loom_gc hot-reloads without restart_required_fields.
	cfg := config.Default()
	cfg.Storage.Blob.LoomMaxStoreBytes = 128 << 20
	cfg.Storage.Blob.LoomGC.Disabled = true
	cfg.Storage.Blob.LoomGC.TriggerRatio = 0.90
	cfg.Storage.Blob.LoomGC.TargetRatio = 0.50
	cfg.Storage.Blob.LoomGC.GraceHours = 3
	cfgBytes, _ := json.Marshal(cfg)

	putReq := httptest.NewRequest(http.MethodPut, "/api/v1/config", bytes.NewReader(cfgBytes))
	putReq.Header.Set("Content-Type", "application/json")
	putRec := httptest.NewRecorder()
	h.ServeHTTP(putRec, putReq)
	if putRec.Code != http.StatusOK {
		t.Fatalf("PUT config = %d body=%s", putRec.Code, putRec.Body.String())
	}
	var putResp struct {
		Applied               bool     `json:"applied"`
		RestartRequiredFields []string `json:"restart_required_fields"`
	}
	if err := json.Unmarshal(putRec.Body.Bytes(), &putResp); err != nil {
		t.Fatal(err)
	}
	if !putResp.Applied || len(putResp.RestartRequiredFields) != 0 {
		t.Fatalf("expected hot-reload with no restart required, got %+v", putResp)
	}

	// Verify stats reflect updated MaxStoreBytes immediately.
	recAfter := httptest.NewRecorder()
	h.ServeHTTP(recAfter, httptest.NewRequest(http.MethodGet, "/api/v1/storage/loom/stats", nil))
	if err := json.Unmarshal(recAfter.Body.Bytes(), &statsBefore); err != nil {
		t.Fatal(err)
	}
	if statsBefore.MaxStoreBytes != 128<<20 {
		t.Fatalf("expected hot-reloaded MaxStoreBytes=128MiB, got %d", statsBefore.MaxStoreBytes)
	}
}

func TestRoomWorkDirCreatePatchAndClear(t *testing.T) {
	ctx := t.Context()
	a, err := app.Open(ctx, app.Options{DataDir: t.TempDir(), ListenOverride: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = a.Close(context.Background()) }()

	h := a.Handler()
	doJSON := func(method, path string, body any, out any) int {
		var rBody io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rBody = bytes.NewReader(b)
		}
		req := httptest.NewRequest(method, path, rBody)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if out != nil && rec.Body.Len() > 0 {
			_ = json.Unmarshal(rec.Body.Bytes(), out)
		}
		return rec.Code
	}

	var persona struct {
		ID string `json:"id"`
	}
	if code := doJSON(http.MethodPost, "/api/v1/personas", map[string]any{"name": "User"}, &persona); code != http.StatusCreated {
		t.Fatalf("create persona = %d", code)
	}
	var char struct {
		ID string `json:"id"`
	}
	if code := doJSON(http.MethodPost, "/api/v1/characters", map[string]any{"name": "Kai"}, &char); code != http.StatusCreated {
		t.Fatalf("create char = %d", code)
	}

	type roomDetailDTO struct {
		Room struct {
			ID      string `json:"id"`
			Version int64  `json:"version"`
			WorkDir string `json:"work_dir"`
		} `json:"room"`
	}
	var detail roomDetailDTO
	if code := doJSON(http.MethodPost, "/api/v1/rooms", map[string]any{
		"title":         "Project Room",
		"mode":          "direct",
		"persona_id":    persona.ID,
		"character_ids": []string{char.ID},
		"work_dir":      "  C:\\work\\alpha  ",
	}, &detail); code != http.StatusCreated || detail.Room.WorkDir != `C:\work\alpha` {
		t.Fatalf("create room work_dir = %d %+v", code, detail)
	}

	var patched roomDetailDTO
	if code := doJSON(http.MethodPatch, "/api/v1/rooms/"+detail.Room.ID, map[string]any{
		"expected_version": detail.Room.Version,
		"work_dir":         "/tmp/beta",
	}, &patched); code != http.StatusOK || patched.Room.WorkDir != "/tmp/beta" {
		t.Fatalf("patch room work_dir = %d %+v", code, patched)
	}

	var cleared roomDetailDTO
	if code := doJSON(http.MethodPatch, "/api/v1/rooms/"+detail.Room.ID, map[string]any{
		"expected_version": patched.Room.Version,
		"work_dir":         "",
	}, &cleared); code != http.StatusOK || cleared.Room.WorkDir != "" {
		t.Fatalf("clear room work_dir = %d %+v", code, cleared)
	}
}

func TestCharacterRoleUpdatesExistingRooms(t *testing.T) {
	ctx := t.Context()
	a, err := app.Open(ctx, app.Options{DataDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close(context.Background()) })
	h := a.Handler()
	request := func(method, path, body string, status int, out any) {
		t.Helper()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(ctx, method, path, strings.NewReader(body)))
		if rec.Code != status {
			t.Fatalf("%s %s returned %d: %s", method, path, rec.Code, rec.Body.String())
		}
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			t.Fatal(err)
		}
	}
	var ch domain.Character
	request(http.MethodPost, "/api/v1/characters", `{"name":"Aria","role":"  Editor  "}`, http.StatusCreated, &ch)
	if ch.Role != "Editor" {
		t.Fatalf("created role = %q, want Editor", ch.Role)
	}
	var persona domain.Persona
	request(http.MethodPost, "/api/v1/personas", `{"name":"Player"}`, http.StatusCreated, &persona)
	type roomView struct {
		Room    domain.Room         `json:"room"`
		Members []domain.RoomMember `json:"members"`
	}
	var created roomView
	request(http.MethodPost, "/api/v1/rooms", fmt.Sprintf(`{"title":"Library","persona_id":%q,"character_ids":[%q]}`, persona.ID, ch.ID), http.StatusCreated, &created)

	checkRole := func(want string) {
		t.Helper()
		checkMember := func(path string, room roomView) {
			t.Helper()
			if len(room.Members) != 1 || room.Members[0].CharacterID != ch.ID {
				t.Fatalf("%s: unexpected members: %+v", path, room.Members)
			}
			if got := room.Members[0].CharacterSnapshot.Role; got != want {
				t.Errorf("%s: role = %q, want %q", path, got, want)
			}
		}
		var detail roomView
		roomPath := "/api/v1/rooms/" + created.Room.ID
		request(http.MethodGet, roomPath, "", http.StatusOK, &detail)
		checkMember(roomPath, detail)
		var list struct {
			Items []roomView `json:"items"`
		}
		request(http.MethodGet, "/api/v1/rooms", "", http.StatusOK, &list)
		for _, item := range list.Items {
			if item.Room.ID == created.Room.ID {
				checkMember("/api/v1/rooms", item)
				return
			}
		}
		t.Fatal("room missing from the list")
	}

	patch := func(fields string, wantRole string) {
		t.Helper()
		var updated domain.Character
		request(http.MethodPatch, "/api/v1/characters/"+ch.ID, fmt.Sprintf(`{"expected_version":%d,%s}`, ch.Version, fields), http.StatusOK, &updated)
		if updated.Role != wantRole {
			t.Fatalf("updated role = %q, want %q", updated.Role, wantRole)
		}
		ch = updated
		checkRole(wantRole)
	}
	checkRole("Editor")
	patch(`"role":"Reviewer"`, "Reviewer")
	patch(`"personality":"Thoughtful"`, "Reviewer")
	patch(`"role":""`, "")
}

func TestMediaAndLiveCharacterAvatar(t *testing.T) {
	ctx := t.Context()
	a, err := app.Open(ctx, app.Options{DataDir: t.TempDir(), ListenOverride: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = a.Close(context.Background()) }()

	h := a.Handler()
	request := func(method, path string, in any, status int, out any) {
		t.Helper()
		var body io.Reader
		if in != nil {
			data, err := json.Marshal(in)
			if err != nil {
				t.Fatal(err)
			}
			body = bytes.NewReader(data)
		}
		req := httptest.NewRequestWithContext(ctx, method, path, body)
		if in != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != status {
			t.Fatalf("%s %s returned %d: %s", method, path, rec.Code, rec.Body.String())
		}
		if out != nil {
			if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
				t.Fatalf("%s %s: %v", method, path, err)
			}
		}
	}

	var char domain.Character
	request(http.MethodPost, "/api/v1/characters", map[string]string{"name": "Aria"}, http.StatusCreated, &char)
	var persona domain.Persona
	request(http.MethodPost, "/api/v1/personas", map[string]string{"name": "Player"}, http.StatusCreated, &persona)

	type roomDetail struct {
		Room    domain.Room         `json:"room"`
		Members []domain.RoomMember `json:"members"`
	}
	createRoom := func(title string) string {
		t.Helper()
		var created roomDetail
		request(http.MethodPost, "/api/v1/rooms", map[string]any{
			"title":         title,
			"persona_id":    persona.ID,
			"character_ids": []string{char.ID},
		}, http.StatusCreated, &created)
		return created.Room.ID
	}
	roomID := createRoom("Library")

	var upload bytes.Buffer
	writer := multipart.NewWriter(&upload)
	part, err := writer.CreateFormFile("file", "avatar.png")
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(part, image.NewNRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/v1/media", &upload)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("upload returned %d: %s", rec.Code, rec.Body.String())
	}
	var media struct {
		ArtifactID string `json:"artifact_id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &media); err != nil || media.ArtifactID == "" {
		t.Fatalf("invalid upload response: %s", rec.Body.String())
	}

	charPath := "/api/v1/characters/" + char.ID
	patchAvatar := func(avatarID string) {
		t.Helper()
		request(http.MethodPatch, charPath, map[string]any{
			"expected_version":   char.Version,
			"avatar_artifact_id": avatarID,
		}, http.StatusOK, &char)
	}
	checkAvatars := func(want map[string]string) {
		t.Helper()
		var list struct {
			Items []roomDetail `json:"items"`
		}
		request(http.MethodGet, "/api/v1/rooms", nil, http.StatusOK, &list)
		if len(list.Items) != len(want) {
			t.Fatalf("unexpected room list: %+v", list.Items)
		}
		for _, item := range list.Items {
			avatarID, ok := want[item.Room.ID]
			if !ok {
				t.Fatalf("unexpected room %s", item.Room.ID)
			}
			roomPath := "/api/v1/rooms/" + item.Room.ID
			var detail roomDetail
			request(http.MethodGet, roomPath, nil, http.StatusOK, &detail)
			for path, members := range map[string][]domain.RoomMember{
				"/api/v1/rooms": item.Members,
				roomPath:        detail.Members,
			} {
				if len(members) != 1 || members[0].CharacterID != char.ID {
					t.Fatalf("%s: unexpected members: %+v", path, members)
				}
				if got := members[0].CharacterSnapshot.AvatarArtifactID; got != avatarID {
					t.Errorf("%s: room %s avatar = %q, want %q", path, item.Room.ID, got, avatarID)
				}
			}
		}
	}

	patchAvatar(media.ArtifactID)
	checkAvatars(map[string]string{roomID: media.ArtifactID})
	roomWithSnapshot := createRoom("Reading Room")
	patchAvatar("")
	checkAvatars(map[string]string{roomID: "", roomWithSnapshot: ""})
	request(http.MethodDelete, charPath, nil, http.StatusNoContent, nil)
	checkAvatars(map[string]string{roomID: "", roomWithSnapshot: media.ArtifactID})

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/v1/media/"+media.ArtifactID, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("get media returned %d: %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q, want nosniff", got)
	}
	if got := rec.Header().Get("Cache-Control"); !strings.Contains(got, "immutable") {
		t.Errorf("Cache-Control = %q, want immutable", got)
	}
}

func TestLivePersonaAvatar(t *testing.T) {
	ctx := t.Context()
	a, err := app.Open(ctx, app.Options{DataDir: t.TempDir(), ListenOverride: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = a.Close(context.Background()) }()

	h := a.Handler()
	request := func(method, path string, in any, status int, out any) {
		t.Helper()
		var body io.Reader
		if in != nil {
			data, err := json.Marshal(in)
			if err != nil {
				t.Fatal(err)
			}
			body = bytes.NewReader(data)
		}
		req := httptest.NewRequestWithContext(ctx, method, path, body)
		if in != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != status {
			t.Fatalf("%s %s returned %d: %s", method, path, rec.Code, rec.Body.String())
		}
		if out != nil {
			if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
				t.Fatalf("%s %s: %v", method, path, err)
			}
		}
	}

	var char domain.Character
	request(http.MethodPost, "/api/v1/characters", map[string]string{"name": "Aria"}, http.StatusCreated, &char)
	var persona domain.Persona
	request(http.MethodPost, "/api/v1/personas", map[string]string{"name": "Player"}, http.StatusCreated, &persona)

	type roomDetail struct {
		Room domain.Room `json:"room"`
	}
	createRoom := func(title string) string {
		t.Helper()
		var created roomDetail
		request(http.MethodPost, "/api/v1/rooms", map[string]any{
			"title":         title,
			"persona_id":    persona.ID,
			"character_ids": []string{char.ID},
		}, http.StatusCreated, &created)
		return created.Room.ID
	}
	roomID := createRoom("Studio")

	var upload bytes.Buffer
	writer := multipart.NewWriter(&upload)
	part, err := writer.CreateFormFile("file", "persona.png")
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(part, image.NewNRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/v1/media", &upload)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("upload returned %d: %s", rec.Code, rec.Body.String())
	}
	var media struct {
		ArtifactID string `json:"artifact_id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &media); err != nil || media.ArtifactID == "" {
		t.Fatalf("invalid upload response: %s", rec.Body.String())
	}

	personaPath := "/api/v1/personas/" + persona.ID
	patchAvatar := func(avatarID string) {
		t.Helper()
		request(http.MethodPatch, personaPath, map[string]any{
			"expected_version":   persona.Version,
			"avatar_artifact_id": avatarID,
		}, http.StatusOK, &persona)
	}
	checkAvatars := func(want map[string]string) {
		t.Helper()
		var list struct {
			Items []roomDetail `json:"items"`
		}
		request(http.MethodGet, "/api/v1/rooms", nil, http.StatusOK, &list)
		if len(list.Items) != len(want) {
			t.Fatalf("unexpected room list: %+v", list.Items)
		}
		for _, item := range list.Items {
			avatarID, ok := want[item.Room.ID]
			if !ok {
				t.Fatalf("unexpected room %s", item.Room.ID)
			}
			roomPath := "/api/v1/rooms/" + item.Room.ID
			var detail roomDetail
			request(http.MethodGet, roomPath, nil, http.StatusOK, &detail)
			for path, got := range map[string]string{
				"/api/v1/rooms": item.Room.PersonaSnapshot.AvatarArtifactID,
				roomPath:        detail.Room.PersonaSnapshot.AvatarArtifactID,
			} {
				if got != avatarID {
					t.Errorf("%s: room %s persona avatar = %q, want %q", path, item.Room.ID, got, avatarID)
				}
			}
		}
	}

	patchAvatar(media.ArtifactID)
	checkAvatars(map[string]string{roomID: media.ArtifactID})
	roomWithSnapshot := createRoom("Gallery")
	patchAvatar("")
	checkAvatars(map[string]string{roomID: "", roomWithSnapshot: ""})
	request(http.MethodDelete, personaPath, nil, http.StatusNoContent, nil)
	checkAvatars(map[string]string{roomID: "", roomWithSnapshot: media.ArtifactID})
}

func TestCharacterGoalsAndRoomCompactionUsageRoutes(t *testing.T) {
	ctx := t.Context()
	a, err := app.Open(ctx, app.Options{DataDir: t.TempDir(), ListenOverride: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = a.Close(context.Background()) }()
	desktop, mobile := a.Handler(), a.MobileHandler()
	request := func(h http.Handler, method, path, body string, status int, output any) {
		t.Helper()
		req := httptest.NewRequestWithContext(ctx, method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != status {
			t.Fatalf("%s %s = %d, want %d: %s", method, path, rec.Code, status, rec.Body.String())
		}
		if output != nil {
			if err := json.Unmarshal(rec.Body.Bytes(), output); err != nil {
				t.Fatal(err)
			}
		}
	}
	const characters = "/api/v1/characters"
	var ch, second domain.Character
	request(desktop, http.MethodPost, characters, `{"name":"Aria","initial_goals":{"long":[" ","  Restore the library  "],"medium":["Find the key"]}}`, http.StatusCreated, &ch)
	if !slices.Equal(ch.InitialGoals.Long, []string{"Restore the library"}) || !slices.Equal(ch.InitialGoals.Medium, []string{"Find the key"}) {
		t.Fatalf("created character goals = %+v", ch.InitialGoals)
	}
	request(desktop, http.MethodPost, characters, `{"name":"Bryn","initial_goals":{"medium":[" Find a map "]}}`, http.StatusCreated, &second)
	var persona domain.Persona
	request(desktop, http.MethodPost, "/api/v1/personas", `{"name":"Player"}`, http.StatusCreated, &persona)
	var detail struct {
		Room    domain.Room         `json:"room"`
		Members []domain.RoomMember `json:"members"`
	}
	request(desktop, http.MethodPost, "/api/v1/rooms", fmt.Sprintf(`{"title":"Library","mode":"group","persona_id":%q,"character_ids":[%q,%q]}`, persona.ID, ch.ID, second.ID), http.StatusCreated, &detail)
	roomPath := "/api/v1/rooms/" + detail.Room.ID
	assertGoals := func(id string, active bool, want ...string) {
		t.Helper()
		for _, m := range detail.Members {
			if m.CharacterID != id {
				continue
			}
			var texts []string
			for _, goal := range m.ActorState.Goals {
				texts = append(texts, goal.Text)
			}
			if m.Active != active || !slices.Equal(texts, want) {
				t.Fatalf("member %q active=%t, goals=%v", id, m.Active, texts)
			}
			return
		}
		t.Fatalf("missing member %q", id)
	}
	assertGoals(ch.ID, true, "Restore the library", "Find the key")
	assertGoals(second.ID, true, "Find a map")
	var updated domain.Character
	request(desktop, http.MethodPatch, characters+"/"+ch.ID,
		fmt.Sprintf(`{"expected_version":%d,"initial_goals":{"long":["  Open an archive "]}}`, ch.Version), http.StatusOK, &updated)
	if !slices.Equal(updated.InitialGoals.Long, []string{"Open an archive"}) || len(updated.InitialGoals.Medium) != 0 {
		t.Fatalf("updated initial goals = %+v", updated.InitialGoals)
	}
	request(desktop, http.MethodPatch, roomPath, fmt.Sprintf(`{"expected_version":%d,"character_ids":[%q]}`, detail.Room.Version, second.ID), http.StatusOK, &detail)
	request(desktop, http.MethodPatch, roomPath, fmt.Sprintf(`{"expected_version":%d,"character_ids":[%q,%q]}`, detail.Room.Version, ch.ID, second.ID), http.StatusOK, &detail)
	assertGoals(ch.ID, true, "Restore the library", "Find the key")
	assertGoals(second.ID, true, "Find a map")

	var compact struct {
		Results []runtime.CompactMemberResult `json:"results"`
	}
	request(desktop, http.MethodPost, roomPath+"/compact", "", http.StatusOK, &compact)
	if len(compact.Results) != 2 || compact.Results[0].Compacted || compact.Results[1].Compacted {
		t.Fatalf("empty history compaction = %+v", compact)
	}
	request(mobile, http.MethodPost, roomPath+"/compact", fmt.Sprintf(`{"character_id":%q}`, ch.ID), http.StatusOK, &compact)
	if len(compact.Results) != 1 || compact.Results[0].CharacterID != ch.ID || compact.Results[0].Error != "" {
		t.Fatalf("targeted mobile compaction = %+v", compact)
	}
	request(desktop, http.MethodPost, roomPath+"/compact", `{"character_id":"missing"}`, http.StatusBadRequest, nil)
	if _, ok := a.Engine().Hub().StartTurn(detail.Room.ID, "busy"); !ok {
		t.Fatal("could not reserve the room for a turn")
	}
	var busy struct {
		Error struct{ Code string }
	}
	request(mobile, http.MethodPost, roomPath+"/compact", "", http.StatusConflict, &busy)
	a.Engine().Hub().FinishTurn(detail.Room.ID, "busy")
	if busy.Error.Code != "session_busy" {
		t.Fatalf("busy error code = %q", busy.Error.Code)
	}
	if err := a.RDB().Usage().Record(ctx, domain.UsageEvent{RoomID: detail.Room.ID, Category: "chat", Model: "chat-1", TotalTokens: 25}); err != nil {
		t.Fatal(err)
	}
	for _, h := range []http.Handler{desktop, mobile} {
		var usage domain.UsageSummary
		request(h, http.MethodGet, roomPath+"/usage", "", http.StatusOK, &usage)
		if usage.RoomID != detail.Room.ID || usage.Totals.Calls != 1 || usage.Totals.TotalTokens != 25 {
			t.Fatalf("room usage = %+v", usage)
		}
	}
	var usage domain.UsageSummary
	request(desktop, http.MethodGet, "/api/v1/usage", "", http.StatusOK, &usage)
	if usage.Totals.TotalTokens != 25 || len(usage.ByRoom) != 1 || usage.ByRoom[0].RoomTitle != "Library" {
		t.Fatalf("global usage = %+v", usage)
	}
	request(mobile, http.MethodGet, "/api/v1/usage", "", http.StatusNotFound, nil)
	request(desktop, http.MethodGet, "/api/v1/rooms/missing/usage", "", http.StatusNotFound, nil)
}

func TestPersonaCharacterProfiles(t *testing.T) {
	ctx := t.Context()
	a, err := app.Open(ctx, app.Options{DataDir: t.TempDir(), ListenOverride: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = a.Close(context.Background()) }()

	h := a.Handler()
	request := func(method, path string, body any, status int, out any) {
		t.Helper()
		var rBody io.Reader
		if body != nil {
			b, err := json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			rBody = bytes.NewReader(b)
		}
		req := httptest.NewRequestWithContext(ctx, method, path, rBody)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != status {
			t.Fatalf("%s %s returned %d: %s", method, path, rec.Code, rec.Body.String())
		}
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			t.Fatal(err)
		}
	}

	var char domain.Character
	request(http.MethodPost, "/api/v1/characters", map[string]any{"name": "Aria"}, http.StatusCreated, &char)
	var persona domain.Persona
	request(http.MethodPost, "/api/v1/personas", map[string]any{
		"name": "Player",
		"character_profiles": map[string]domain.PersonaCharacterProfile{
			" " + char.ID + " ": {FirstImpression: " Curious\n", Settings: "\tOld friends "},
			"empty":             {Settings: " "},
		},
	}, http.StatusCreated, &persona)
	wantProfiles := map[string]domain.PersonaCharacterProfile{
		char.ID: {FirstImpression: "Curious", Settings: "Old friends"},
	}
	if !maps.Equal(persona.CharacterProfiles, wantProfiles) {
		t.Fatalf("created persona profiles = %+v, want %+v", persona.CharacterProfiles, wantProfiles)
	}

	personaPath := "/api/v1/personas/" + persona.ID
	var patched domain.Persona
	request(http.MethodPatch, personaPath, map[string]any{
		"expected_version": persona.Version,
		"description":      "Traveler",
	}, http.StatusOK, &patched)
	if !maps.Equal(patched.CharacterProfiles, wantProfiles) {
		t.Fatalf("patched persona profiles = %+v, want %+v", patched.CharacterProfiles, wantProfiles)
	}

	type roomDetail struct {
		Room domain.Room `json:"room"`
	}
	var created roomDetail
	request(http.MethodPost, "/api/v1/rooms", map[string]any{
		"title":         "Library",
		"mode":          "direct",
		"persona_id":    persona.ID,
		"character_ids": []string{char.ID},
	}, http.StatusCreated, &created)
	if !maps.Equal(created.Room.PersonaSnapshot.CharacterProfiles, wantProfiles) {
		t.Fatalf("new room persona snapshot profiles = %+v, want %+v", created.Room.PersonaSnapshot.CharacterProfiles, wantProfiles)
	}

	var cleared map[string]json.RawMessage
	request(http.MethodPatch, personaPath, map[string]any{
		"expected_version":   patched.Version,
		"character_profiles": map[string]domain.PersonaCharacterProfile{},
	}, http.StatusOK, &cleared)
	if raw, ok := cleared["character_profiles"]; ok {
		t.Fatalf("cleared response still contains character_profiles: %s", raw)
	}

	var saved roomDetail
	request(http.MethodGet, "/api/v1/rooms/"+created.Room.ID, nil, http.StatusOK, &saved)
	if !maps.Equal(saved.Room.PersonaSnapshot.CharacterProfiles, wantProfiles) {
		t.Fatalf("saved room persona snapshot profiles = %+v, want %+v", saved.Room.PersonaSnapshot.CharacterProfiles, wantProfiles)
	}
}

func TestCharacterValuesVisibleAcrossRoomsInDetailAndMemoriesAPI(t *testing.T) {
	ctx := t.Context()
	a, err := app.Open(ctx, app.Options{DataDir: t.TempDir(), ListenOverride: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = a.Close(context.Background()) }()
	h := a.Handler()
	request := func(method, path, body string, status int, out any) {
		t.Helper()
		req := httptest.NewRequestWithContext(ctx, method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != status {
			t.Fatalf("%s %s returned %d: %s", method, path, rec.Code, rec.Body.String())
		}
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			t.Fatal(err)
		}
	}
	var persona domain.Persona
	request(http.MethodPost, "/api/v1/personas", `{"name":"Player"}`, http.StatusCreated, &persona)
	var char domain.Character
	request(http.MethodPost, "/api/v1/characters", `{"name":"Sora"}`, http.StatusCreated, &char)
	characterPath := "/api/v1/characters/" + char.ID
	request(http.MethodPatch, characterPath, `{"expected_version":1,"background":"Archivist","initial_values":[]}`, http.StatusOK, &char)
	if char.Version != 2 || char.Background != "Archivist" || char.ValuesRevision != 0 || len(char.Values) != 0 {
		t.Fatalf("empty initial values patch returned version=%d background=%q revision=%d values=%+v", char.Version, char.Background, char.ValuesRevision, char.Values)
	}
	request(http.MethodPatch, characterPath, `{"expected_version":2,"initial_values":["First Rule"]}`, http.StatusOK, &char)
	if char.Version != 3 || char.ValuesRevision != 1 || len(char.Values) != 1 || char.Values[0].Text != "First Rule" {
		t.Fatalf("initial values patch returned version=%d revision=%d values=%+v", char.Version, char.ValuesRevision, char.Values)
	}
	type roomDetail struct {
		Room    domain.Room         `json:"room"`
		Members []domain.RoomMember `json:"members"`
	}
	rooms := make([]roomDetail, 2)
	for i, title := range []string{"Room A", "Room B"} {
		body := fmt.Sprintf(`{"title":%q,"mode":"direct","persona_id":%q,"character_ids":[%q]}`, title, persona.ID, char.ID)
		request(http.MethodPost, "/api/v1/rooms", body, http.StatusCreated, &rooms[i])
	}
	_, err = a.RDB().Characters().UpdateValues(ctx, char.ID, 1, append(char.Values, domain.CharacterValue{
		ID: "v-shared", Text: "Shared Across Rooms",
	}))
	if err != nil {
		t.Fatal(err)
	}
	request(http.MethodPatch, characterPath, `{"expected_version":3,"initial_values":["New Initial Rule"]}`, http.StatusOK, &char)
	assertValues := func(path string, revision int64, values []domain.CharacterValue) {
		t.Helper()
		if revision != 2 || !slices.ContainsFunc(values, func(value domain.CharacterValue) bool { return value.Text == "Shared Across Rooms" }) {
			t.Errorf("%s returned values_revision=%d values=%+v", path, revision, values)
		}
	}
	assertValues(characterPath, char.ValuesRevision, char.Values)
	for _, room := range rooms {
		path := "/api/v1/rooms/" + room.Room.ID
		var detail roomDetail
		request(http.MethodGet, path, "", http.StatusOK, &detail)
		if len(detail.Members) != 1 || detail.Members[0].CharacterID != char.ID {
			t.Fatalf("%s returned unexpected members: %+v", path, detail.Members)
		}
		state := detail.Members[0].ActorState
		assertValues(path, state.ValuesRevision, state.Values)
	}
	path := "/api/v1/rooms/" + rooms[1].Room.ID + "/memories"
	var memories struct {
		Values         map[string][]domain.CharacterValue `json:"values"`
		ValuesRevision map[string]int64                   `json:"values_revision"`
	}
	request(http.MethodGet, path, "", http.StatusOK, &memories)
	assertValues(path, memories.ValuesRevision[char.ID], memories.Values[char.ID])
}

func TestValueWorkerUsesMinimumContextWindowAcrossActiveRooms(t *testing.T) {
	largeCandidate := strings.TrimSpace(strings.Repeat("Preserve detailed records. ", 24))
	const boundedEdit = "Keep records."
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/models":
			_, _ = io.WriteString(w, `{"object":"list","data":[{"id":"m1","context_length":16384}]}`)
		case "/v1/chat/completions":
			var req struct {
				Messages []struct{ Content string }
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Messages) < 2 {
				http.Error(w, "invalid consolidation request", http.StatusBadRequest)
				return
			}
			text := largeCandidate
			if strings.Contains(req.Messages[0].Content, "Target 40 tokens and stay under 80 tokens total") &&
				strings.Contains(req.Messages[len(req.Messages)-1].Content, "exceeds limit 80;") {
				text = boundedEdit
			}
			edits := fmt.Sprintf(`[{"id":null,"text":%q}]`, text)
			_, _ = fmt.Fprintf(w, `{"id":"r1","object":"chat.completion","model":"m1","choices":[{"index":0,"message":{"role":"assistant","content":%q},"finish_reason":"stop"}]}`, edits)
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()

	dataDir := t.TempDir()
	cfg := config.Default()
	cfg.LLM.Providers = []gateway.ProviderConfig{{
		ID: "mock", Type: "openai-compatible", Enabled: true, BaseURL: upstream.URL + "/v1",
	}}
	cfg.LLM.Roles.ChatModel = "mock/m1"
	cfg.LLM.Roles.MemoryModel = "mock/m1"
	if err := config.Save(filepath.Join(dataDir, config.FileName), cfg); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	a, err := app.Open(ctx, app.Options{DataDir: dataDir})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = a.Close(context.Background()) }()
	rdb := a.RDB()
	persona, err := rdb.Personas().Create(ctx, domain.Persona{Name: "Player"})
	if err != nil {
		t.Fatal(err)
	}
	char, err := rdb.Characters().Create(ctx, domain.Character{Name: "Sora", InitialValues: []string{"Initial rule"}})
	if err != nil {
		t.Fatal(err)
	}
	createRoom := func(title string, window int) domain.Room {
		t.Helper()
		room, err := rdb.Rooms().Create(ctx, domain.Room{
			Title: title, Mode: domain.RoomModeDirect, PersonaID: persona.ID,
			ModelOverrides: &domain.ModelPrefs{ContextWindowOverride: window},
		}, []domain.RoomMember{{CharacterID: char.ID, CharacterSnapshot: char, Active: true}})
		if err != nil {
			t.Fatal(err)
		}
		return room
	}
	roomA := createRoom("Room A", 400)
	roomB := createRoom("Room B", 4000)
	candidates, err := json.Marshal([]string{largeCandidate})
	if err != nil {
		t.Fatal(err)
	}
	if err := rdb.Memories().CreateValueJob(ctx, domain.ValueJob{
		ID: "cross-room-job", RoomID: roomB.ID, CharacterID: char.ID, BaseValuesRevision: char.ValuesRevision,
		CandidatesJSON: string(candidates), Status: domain.ValueJobQueued, NextRunAt: domain.NowMS(),
	}); err != nil {
		t.Fatal(err)
	}

	waitCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	var updated domain.Character
	for {
		select {
		case <-waitCtx.Done():
			t.Fatal("value worker did not consolidate the cross-room job")
		case <-ticker.C:
		}
		updated, err = rdb.Characters().Get(waitCtx, char.ID)
		if err != nil {
			t.Fatal(err)
		}
		if updated.ValuesRevision > char.ValuesRevision {
			break
		}
	}
	if len(updated.Values) != 2 || updated.Values[1].Text != boundedEdit {
		t.Fatalf("expected the 80-token limit to force the bounded edit, got %+v", updated.Values)
	}

	cleared, err := rdb.Characters().UpdateValues(ctx, char.ID, updated.ValuesRevision, nil)
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	a.Handler().ServeHTTP(rec, httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/v1/rooms/"+roomA.ID+"/memories", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET memories returned %d: %s", rec.Code, rec.Body.String())
	}
	var memories struct {
		Values         map[string]json.RawMessage `json:"values"`
		ValuesRevision map[string]int64           `json:"values_revision"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &memories); err != nil {
		t.Fatal(err)
	}
	if got := memories.Values[char.ID]; string(got) != "[]" || memories.ValuesRevision[char.ID] != cleared.ValuesRevision {
		t.Fatalf("GET memories returned values=%s revision=%d, want [] at revision %d", got, memories.ValuesRevision[char.ID], cleared.ValuesRevision)
	}
}

func TestMessagesToolInvocationsAndCompactionFiltering(t *testing.T) {
	workDir := t.TempDir()
	if err := writeTestFile(filepath.Join(workDir, "note.txt"), []byte("secret note")); err != nil {
		t.Fatal(err)
	}

	var streamRound atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			_, _ = io.WriteString(w, `{"object":"list","data":[{"id":"m1","context_length":16384}]}`)
		case "/v1/chat/completions":
			body, _ := io.ReadAll(r.Body)
			var req struct {
				Stream   bool `json:"stream"`
				Messages []struct {
					Role    string `json:"role"`
					Content string `json:"content"`
				} `json:"messages"`
			}
			_ = json.Unmarshal(body, &req)
			if !req.Stream {
				w.Header().Set("Content-Type", "application/json")
				if len(req.Messages) > 0 && strings.Contains(req.Messages[0].Content, "running memory summary") {
					_, _ = io.WriteString(w, `{"id":"sum1","object":"chat.completion","model":"m1","choices":[{"index":0,"message":{"role":"assistant","content":"Compacted earlier tool turn."},"finish_reason":"stop"}]}`)
					return
				}
				_, _ = io.WriteString(w, `{"id":"r1","object":"chat.completion","model":"m1","choices":[{"index":0,"message":{"role":"assistant","content":"[]"},"finish_reason":"stop"}]}`)
				return
			}

			w.Header().Set("Content-Type", "text/event-stream")
			hasToolResult := false
			for _, m := range req.Messages {
				if m.Role == "tool" && strings.Contains(m.Content, "secret note") {
					hasToolResult = true
					break
				}
			}
			switch {
			case streamRound.Add(1) == 1:
				_, _ = io.WriteString(w, `data: {"id":"c1","object":"chat.completion.chunk","model":"m1","choices":[{"index":0,"delta":{"role":"assistant","reasoning_content":"first inspect note","tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"read_file","arguments":"{\"path\":\"note.txt\"}"}}]},"finish_reason":"tool_calls"}]}`+"\n\n")
			case hasToolResult && !strings.Contains(string(body), "Compaction trigger"):
				_, _ = io.WriteString(w, `data: {"id":"c2","object":"chat.completion.chunk","model":"m1","choices":[{"index":0,"delta":{"role":"assistant","content":"<think>verified note content</think>Read note: secret note."},"finish_reason":"stop"}]}`+"\n\n")
			default:
				_, _ = io.WriteString(w, `data: {"id":"c3","object":"chat.completion.chunk","model":"m1","choices":[{"index":0,"delta":{"role":"assistant","reasoning_content":"turn 2 thought","content":"Compaction turn complete."},"finish_reason":"stop"}]}`+"\n\n")
			}
			_, _ = io.WriteString(w, "data: [DONE]\n\n")
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()

	dataDir := t.TempDir()
	cfg := config.Default()
	cfg.LLM.Providers = []gateway.ProviderConfig{{
		ID:      "mock",
		Type:    "openai-compatible",
		Enabled: true,
		BaseURL: upstream.URL + "/v1",
	}}
	cfg.LLM.Roles.ChatModel = "mock/m1"
	cfg.LLM.Roles.MemoryModel = "mock/m1"
	if err := config.Save(filepath.Join(dataDir, config.FileName), cfg); err != nil {
		t.Fatal(err)
	}

	ctx := t.Context()
	a, err := app.Open(ctx, app.Options{DataDir: dataDir, ListenOverride: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = a.Close(context.Background()) }()

	srv := httptest.NewServer(a.Handler())
	defer srv.Close()

	doJSON := func(method, path string, payload any, out any) int {
		var body io.Reader
		if payload != nil {
			b, _ := json.Marshal(payload)
			body = bytes.NewReader(b)
		}
		req, _ := http.NewRequestWithContext(ctx, method, srv.URL+path, body)
		if payload != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		defer func() { _ = resp.Body.Close() }()
		raw, _ := io.ReadAll(resp.Body)
		if out != nil && len(raw) > 0 {
			if err := json.Unmarshal(raw, out); err != nil {
				t.Fatalf("decode %s: %v body=%s", path, err, string(raw))
			}
		}
		return resp.StatusCode
	}

	var persona domain.Persona
	if code := doJSON(http.MethodPost, "/api/v1/personas", map[string]any{"name": "Alex", "is_default": true}, &persona); code != http.StatusCreated {
		t.Fatalf("create persona = %d", code)
	}
	var char domain.Character
	if code := doJSON(http.MethodPost, "/api/v1/characters", map[string]any{
		"name":        "Hana",
		"model_prefs": map[string]any{"context_window_override": 400},
	}, &char); code != http.StatusCreated {
		t.Fatalf("create character = %d", code)
	}
	var roomDetail struct {
		Room domain.Room `json:"room"`
	}
	if code := doJSON(http.MethodPost, "/api/v1/rooms", map[string]any{
		"title":                  "Tool Room",
		"mode":                   "direct",
		"persona_id":             persona.ID,
		"character_ids":          []string{char.ID},
		"approval_mode_override": "bypass",
		"work_dir":               workDir,
	}, &roomDetail); code != http.StatusCreated {
		t.Fatalf("create room = %d", code)
	}

	sseCtx, cancelSSE := context.WithCancel(ctx)
	defer cancelSSE()
	sseReq, _ := http.NewRequestWithContext(sseCtx, http.MethodGet, srv.URL+"/api/v1/rooms/"+roomDetail.Room.ID+"/stream", nil)
	sseResp, err := http.DefaultClient.Do(sseReq)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sseResp.Body.Close() }()

	eventsCh := make(chan string, 64)
	go func() {
		scanner := bufio.NewScanner(sseResp.Body)
		for scanner.Scan() {
			if line := scanner.Text(); strings.HasPrefix(line, "event: ") {
				eventsCh <- strings.TrimPrefix(line, "event: ")
			}
		}
	}()
	waitTurnCompleted := func() {
		deadline := time.After(5 * time.Second)
		for {
			select {
			case ev := <-eventsCh:
				if ev == "turn.completed" {
					return
				}
			case <-deadline:
				t.Fatal("timed out waiting for turn.completed")
			}
		}
	}

	// Turn 1: tool call + thinking before compaction
	if code := doJSON(http.MethodPost, "/api/v1/rooms/"+roomDetail.Room.ID+"/turns", map[string]any{
		"request_id": "t1",
		"text":       "Read note.txt",
	}, nil); code != http.StatusAccepted {
		t.Fatalf("turn 1 = %d", code)
	}
	waitTurnCompleted()

	var beforeCompact struct {
		Items           []domain.Message        `json:"items"`
		ToolInvocations []domain.ToolInvocation `json:"tool_invocations"`
	}
	if code := doJSON(http.MethodGet, "/api/v1/rooms/"+roomDetail.Room.ID+"/messages?limit=20", nil, &beforeCompact); code != http.StatusOK {
		t.Fatalf("messages before compaction = %d", code)
	}
	if len(beforeCompact.Items) != 2 || len(beforeCompact.ToolInvocations) != 1 || beforeCompact.ToolInvocations[0].ToolName != "read_file" {
		t.Fatalf("expected 2 messages and 1 read_file tool invocation before compaction, got items=%d invs=%+v", len(beforeCompact.Items), beforeCompact.ToolInvocations)
	}
	var meta1 map[string]any
	if err := json.Unmarshal([]byte(beforeCompact.Items[1].MetadataJSON), &meta1); err != nil || meta1["thinking"] != "first inspect note\n\nverified note content" {
		t.Fatalf("expected thinking before compaction, got %q (err=%v)", beforeCompact.Items[1].MetadataJSON, err)
	}

	// Turn 2: long prompt triggers compaction covering Turn 1 (seq 1..2).
	if code := doJSON(http.MethodPost, "/api/v1/rooms/"+roomDetail.Room.ID+"/turns", map[string]any{
		"request_id": "t2",
		"text":       strings.Repeat("Compaction trigger text block ", 35),
	}, nil); code != http.StatusAccepted {
		t.Fatalf("turn 2 = %d", code)
	}
	waitTurnCompleted()

	var afterCompact struct {
		Items           []domain.Message        `json:"items"`
		ToolInvocations []domain.ToolInvocation `json:"tool_invocations"`
	}
	if code := doJSON(http.MethodGet, "/api/v1/rooms/"+roomDetail.Room.ID+"/messages?limit=20", nil, &afterCompact); code != http.StatusOK {
		t.Fatalf("messages after compaction = %d", code)
	}
	if len(afterCompact.ToolInvocations) != 0 {
		t.Fatalf("expected compacted turn 1 tool invocations omitted, got %+v", afterCompact.ToolInvocations)
	}
	if len(afterCompact.Items) != 4 {
		t.Fatalf("expected 4 messages, got %d", len(afterCompact.Items))
	}
	if afterCompact.Items[1].MetadataJSON != "" {
		var stripped map[string]any
		_ = json.Unmarshal([]byte(afterCompact.Items[1].MetadataJSON), &stripped)
		if _, hasThinking := stripped["thinking"]; hasThinking {
			t.Fatalf("expected thinking stripped from compacted message metadata, got %q", afterCompact.Items[1].MetadataJSON)
		}
	}
	var meta2 map[string]any
	if err := json.Unmarshal([]byte(afterCompact.Items[3].MetadataJSON), &meta2); err != nil || meta2["thinking"] != "turn 2 thought" {
		t.Fatalf("expected uncompacted turn 2 thinking preserved, got %q", afterCompact.Items[3].MetadataJSON)
	}
}

func TestRoomDetailReturnsOnlyLatestTurnInteractions(t *testing.T) {
	ctx := t.Context()
	opts := app.Options{DataDir: t.TempDir(), ListenOverride: "127.0.0.1:0"}
	a, err := app.Open(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = a.Close(context.Background()) }()

	rdb := a.RDB()
	persona, err := rdb.Personas().Create(ctx, domain.Persona{Name: "Alex"})
	if err != nil {
		t.Fatal(err)
	}
	character, err := rdb.Characters().Create(ctx, domain.Character{Name: "Hana"})
	if err != nil {
		t.Fatal(err)
	}
	room, err := rdb.Rooms().Create(ctx, domain.Room{
		Title: "Pending interactions", Mode: domain.RoomModeDirect, PersonaID: persona.ID, PersonaSnapshot: persona,
	}, []domain.RoomMember{{CharacterID: character.ID, CharacterSnapshot: character, Active: true}})
	if err != nil {
		t.Fatal(err)
	}
	seedTurn := func(requestID string, status domain.TurnStatus, createdAt int64) domain.Turn {
		t.Helper()
		turn, _, err := rdb.Turns().CreateOrGetIdempotent(ctx, domain.Turn{
			RoomID: room.ID, RequestID: requestID, InputHash: requestID, Status: status, CreatedAt: createdAt,
		})
		if err != nil {
			t.Fatal(err)
		}
		return turn
	}
	approvalTurn := seedTurn("approval", domain.TurnStatusAwaitingApproval, 1)
	invocation := domain.ToolInvocation{
		ID: "pending-invocation", TurnID: approvalTurn.ID, RoomID: room.ID, ActorID: character.ID,
		CallID: "call-1", ToolName: "read_file", ToolSource: domain.ToolSourceBuiltin,
		GateMode: domain.ApprovalRequest, Status: domain.ToolStatusPendingApproval,
	}
	if err := rdb.Tools().CreateInvocation(ctx, invocation); err != nil {
		t.Fatal(err)
	}
	questionTurn := seedTurn("question", domain.TurnStatusAwaitingUser, 2)
	question := domain.UserQuestion{
		ID: "pending-question", TurnID: questionTurn.ID, RoomID: room.ID, ActorID: character.ID,
		Prompt: "What should we do next?", AllowFreeform: true, Status: domain.QuestionStatusPending,
	}
	if err := rdb.Tools().CreateQuestion(ctx, question); err != nil {
		t.Fatal(err)
	}
	type roomInteractions struct {
		Turns                 []domain.Turn           `json:"turns"`
		PendingApprovals      []domain.ToolInvocation `json:"pending_approvals"`
		PendingQuestions      []domain.UserQuestion   `json:"pending_questions"`
		ActiveToolInvocations []domain.ToolInvocation `json:"active_tool_invocations"`
	}
	getDetail := func(handler http.Handler) roomInteractions {
		t.Helper()
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/rooms/"+room.ID, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET room returned %d, body=%s", rec.Code, rec.Body.String())
		}
		var detail roomInteractions
		if err := json.Unmarshal(rec.Body.Bytes(), &detail); err != nil {
			t.Fatal(err)
		}
		return detail
	}
	detail := getDetail(a.Handler())
	if len(detail.PendingQuestions) != 1 || detail.PendingQuestions[0].ID != question.ID || len(detail.PendingApprovals) != 0 {
		t.Errorf("expected only the latest question, got approvals %+v and questions %+v", detail.PendingApprovals, detail.PendingQuestions)
	}

	for i := range 25 {
		seedTurn(fmt.Sprintf("completed-%d", i), domain.TurnStatusCompleted, int64(i+3))
	}

	detail = getDetail(a.Handler())
	if len(detail.Turns) != 20 {
		t.Fatalf("got %d recent turns, want 20", len(detail.Turns))
	}
	for _, turn := range detail.Turns {
		if turn.Status != domain.TurnStatusCompleted {
			t.Errorf("unexpected turn %q with status %s in recent turns", turn.ID, turn.Status)
		}
	}
	if len(detail.PendingApprovals) != 0 || len(detail.PendingQuestions) != 0 || len(detail.ActiveToolInvocations) != 0 {
		t.Errorf("superseded interactions appeared in room detail: %+v", detail)
	}

	latest := seedTurn("latest-approval", domain.TurnStatusAwaitingApproval, 28)
	current := invocation
	current.ID = "latest-invocation"
	current.TurnID = latest.ID
	if err := rdb.Tools().CreateInvocation(ctx, current); err != nil {
		t.Fatal(err)
	}
	if err := a.Close(ctx); err != nil {
		t.Fatal(err)
	}
	reopened, err := app.Open(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reopened.Close(context.Background()) }()
	detail = getDetail(reopened.Handler())
	if len(detail.PendingApprovals) != 1 || detail.PendingApprovals[0].ID != current.ID || len(detail.PendingQuestions) != 0 {
		t.Errorf("expected only the latest approval after restart, got approvals %+v and questions %+v", detail.PendingApprovals, detail.PendingQuestions)
	}
	if len(detail.ActiveToolInvocations) != 1 || detail.ActiveToolInvocations[0].ID != current.ID {
		t.Errorf("active invocations after restart = %+v, want %s", detail.ActiveToolInvocations, current.ID)
	}
	oldInvocation, err := reopened.RDB().Tools().GetInvocation(ctx, invocation.ID)
	if err != nil || oldInvocation.Status != domain.ToolStatusCancelled {
		t.Errorf("superseded invocation after restart = %+v, err = %v", oldInvocation, err)
	}
	oldQuestion, err := reopened.RDB().Tools().GetQuestion(ctx, question.ID)
	if err != nil || oldQuestion.Status != domain.QuestionStatusCancelled {
		t.Errorf("superseded question after restart = %+v, err = %v", oldQuestion, err)
	}
}

func TestReindexEarlyBackendErrorDoesNotHangAndCloseCompletes(t *testing.T) {
	var failIndex atomic.Bool
	osSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if failIndex.Load() && r.Method == http.MethodPut {
			http.Error(w, `{"error":"forced rebuild failure"}`, http.StatusInternalServerError)
			return
		}
		if r.Method == http.MethodGet && strings.Contains(r.URL.Path, "/_alias/") {
			http.Error(w, `{"error":"no alias"}`, http.StatusNotFound)
			return
		}
		if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/_aliases") {
			_, _ = io.WriteString(w, `{"acknowledged":true}`)
			return
		}
		_, _ = io.WriteString(w, `{"acknowledged":true}`)
	}))
	defer osSrv.Close()

	dataDir := t.TempDir()
	cfg := config.Default()
	cfg.Storage.Search.Driver = "opensearch"
	cfg.Storage.Search.OpenSearch.Endpoint = osSrv.URL
	if err := config.Save(filepath.Join(dataDir, config.FileName), cfg); err != nil {
		t.Fatal(err)
	}

	a, err := app.Open(t.Context(), app.Options{DataDir: dataDir, ListenOverride: "127.0.0.1:0"})
	if err != nil {
		t.Fatalf("app.Open: %v", err)
	}

	persona, _ := a.RDB().Personas().Create(t.Context(), domain.Persona{Name: "Alex"})
	char, _ := a.RDB().Characters().Create(t.Context(), domain.Character{Name: "Hana"})
	rm, _ := a.RDB().Rooms().Create(t.Context(), domain.Room{
		Title: "Bulk Room", Mode: domain.RoomModeDirect, PersonaID: persona.ID, PersonaSnapshot: persona,
	}, []domain.RoomMember{{CharacterID: char.ID, CharacterSnapshot: char, Active: true}})
	trn, _, _ := a.RDB().Turns().CreateOrGetIdempotent(t.Context(), domain.Turn{
		RoomID: rm.ID, RequestID: "seed-bulk", InputHash: "h", Status: domain.TurnStatusCompleted,
	})
	// Seed > 64 messages (docsCh buffer size) so producer would block if consumer failure didn't cancel it.
	for i := range 90 {
		if _, err := a.RDB().Messages().Append(t.Context(), domain.Message{
			RoomID: rm.ID, TurnID: trn.ID, Role: domain.MessageRoleUser, AuthorID: persona.ID, AuthorName: "Alex",
			Content: strings.Repeat("message payload ", 3), ObservedBy: []string{persona.ID, char.ID}, CreatedAt: int64(1000 + i),
		}); err != nil {
			t.Fatal(err)
		}
	}

	failIndex.Store(true)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/storage/reindex", nil)
	rec := httptest.NewRecorder()
	a.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("reindex status = %d body=%s", rec.Code, rec.Body.String())
	}

	closeDone := make(chan error, 1)
	go func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		closeDone <- a.Close(closeCtx)
	}()

	select {
	case closeErr := <-closeDone:
		if closeErr != nil {
			t.Fatalf("Close returned error: %v", closeErr)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("App.Close hung waiting on deadlocked reindex")
	}
}

func TestConfigPutPreservesGatewayAndRefCountsRetirement(t *testing.T) {
	llmSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/models" {
			_, _ = io.WriteString(w, `{"object":"list","data":[{"id":"m1"}]}`)
			return
		}
		http.NotFound(w, r)
	}))
	defer llmSrv.Close()

	dataDir := t.TempDir()
	cfg := config.Default()
	cfg.LLM.Providers = []gateway.ProviderConfig{{
		ID:      "mock",
		Type:    "openai-compatible",
		Enabled: true,
		BaseURL: llmSrv.URL + "/v1",
	}}
	cfg.LLM.Roles.ChatModel = "mock/m1"
	if err := config.Save(filepath.Join(dataDir, config.FileName), cfg); err != nil {
		t.Fatal(err)
	}

	a, err := app.Open(t.Context(), app.Options{DataDir: dataDir, ListenOverride: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = a.Close(context.Background()) }()

	gwBefore := a.Gateway()
	if gwBefore == nil {
		t.Fatal("expected initial gateway")
	}

	// Changing non-provider tool setting must NOT rebuild or close the gateway.
	cfgNonProvider := cfg
	cfgNonProvider.Tools.MaxToolRounds = 180
	raw, _ := json.Marshal(cfgNonProvider)
	req := httptest.NewRequest(http.MethodPut, "/api/v1/config", bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	a.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /config non-provider = %d body=%s", rec.Code, rec.Body.String())
	}
	if a.Gateway() != gwBefore {
		t.Fatal("expected non-provider config update to keep the existing Gateway pointer untouched")
	}

	// Hold an active snapshot across a provider config change, then release it.
	snap := a.Snapshot()
	cfgProviderChanged := cfgNonProvider
	cfgProviderChanged.LLM.Roles.ChatReasoningEffort = ""
	cfgProviderChanged.LLM.Providers = []gateway.ProviderConfig{{
		ID:      "mock",
		Type:    "openai-compatible",
		Prefix:  "mock2",
		Enabled: true,
		BaseURL: llmSrv.URL + "/v1",
	}}
	raw2, _ := json.Marshal(cfgProviderChanged)
	req2 := httptest.NewRequest(http.MethodPut, "/api/v1/config", bytes.NewReader(raw2))
	req2.Header.Set("Content-Type", "application/json")
	rec2 := httptest.NewRecorder()
	a.Handler().ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("PUT /config provider change = %d body=%s", rec2.Code, rec2.Body.String())
	}
	if a.Gateway() == nil || a.Gateway() == gwBefore {
		t.Fatal("expected provider config change to install a fresh Gateway")
	}
	snap.Close()
}

func TestPatchRoomRejectsOversizedValuesForNewAndReactivatedMembers(t *testing.T) {
	ctx := t.Context()
	a, err := app.Open(ctx, app.Options{DataDir: t.TempDir(), ListenOverride: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = a.Close(context.Background()) }()
	rdb := a.RDB()
	persona, err := rdb.Personas().Create(ctx, domain.Persona{Name: "Player"})
	if err != nil {
		t.Fatal(err)
	}
	createCharacter := func(name string) domain.Character {
		t.Helper()
		ch, err := rdb.Characters().Create(ctx, domain.Character{Name: name, InitialValues: []string{"Keep records."}})
		if err != nil {
			t.Fatal(err)
		}
		return ch
	}
	active := createCharacter("Active")
	inactive := createCharacter("Inactive")
	newcomer := createCharacter("New")
	room, err := rdb.Rooms().Create(ctx, domain.Room{
		Title: "Original Title", Mode: domain.RoomModeGroup, PersonaID: persona.ID,
	}, []domain.RoomMember{
		{CharacterID: active.ID, CharacterSnapshot: active, Active: true},
		{
			CharacterID: inactive.ID, CharacterSnapshot: inactive,
			ActorState: domain.ActorState{Values: inactive.Values, ValuesRevision: inactive.ValuesRevision},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, ch := range []domain.Character{inactive, newcomer} {
		if _, err := rdb.Characters().UpdateValues(ctx, ch.ID, ch.ValuesRevision, []domain.CharacterValue{{
			ID: ch.Values[0].ID, Text: strings.Repeat("Keep detailed records. ", 100),
		}}); err != nil {
			t.Fatal(err)
		}
	}

	h := a.Handler()
	for _, ch := range []domain.Character{newcomer, inactive} {
		t.Run(ch.Name, func(t *testing.T) {
			body := fmt.Sprintf(`{"expected_version":%d,"title":"Should Not Persist","character_ids":[%q,%q],"model_overrides":{"context_window_override":400}}`, room.Version, active.ID, ch.ID)
			req := httptest.NewRequestWithContext(ctx, http.MethodPatch, "/api/v1/rooms/"+room.ID, strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			var response struct {
				Error struct {
					Code string `json:"code"`
				} `json:"error"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil || rec.Code != http.StatusUnprocessableEntity || response.Error.Code != "values_too_large" {
				t.Fatalf("PATCH room returned %d: %s", rec.Code, rec.Body.String())
			}
			gotRoom, err := rdb.Rooms().Get(ctx, room.ID)
			if err != nil || gotRoom.Title != room.Title || gotRoom.Version != room.Version || gotRoom.ModelOverrides != nil {
				t.Fatalf("room after rejected patch = %+v, err=%v", gotRoom, err)
			}
			members, err := rdb.Rooms().ListMembers(ctx, room.ID)
			if err != nil || len(members) != 2 || !slices.ContainsFunc(members, func(m domain.RoomMember) bool {
				return m.CharacterID == inactive.ID && !m.Active
			}) || !slices.ContainsFunc(members, func(m domain.RoomMember) bool {
				return m.CharacterID == active.ID && m.Active
			}) {
				t.Fatalf("members after rejected patch = %+v, err=%v", members, err)
			}
		})
	}
}

func TestPatchRoomTransactionalRollbackAndOrphanRecoveryOnOpen(t *testing.T) {
	dataDir := t.TempDir()
	a, err := app.Open(t.Context(), app.Options{DataDir: dataDir, ListenOverride: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}

	h := a.Handler()
	doJSON := func(handler http.Handler, method, path string, body any, out any) int {
		var rBody io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rBody = bytes.NewReader(b)
		}
		req := httptest.NewRequest(method, path, rBody)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if out != nil && rec.Body.Len() > 0 {
			_ = json.Unmarshal(rec.Body.Bytes(), out)
		}
		return rec.Code
	}

	var persona domain.Persona
	_ = doJSON(h, http.MethodPost, "/api/v1/personas", map[string]any{"name": "User"}, &persona)
	var char domain.Character
	_ = doJSON(h, http.MethodPost, "/api/v1/characters", map[string]any{"name": "Kai"}, &char)

	var created struct {
		Room domain.Room `json:"room"`
	}
	if code := doJSON(h, http.MethodPost, "/api/v1/rooms", map[string]any{
		"title":         "Original Title",
		"mode":          "group",
		"persona_id":    persona.ID,
		"character_ids": []string{char.ID},
	}, &created); code != http.StatusCreated {
		t.Fatalf("create room = %d", code)
	}

	// Failed PATCH with nonexistent character must roll back the title update too.
	if code := doJSON(h, http.MethodPatch, "/api/v1/rooms/"+created.Room.ID, map[string]any{
		"expected_version": created.Room.Version,
		"title":            "Should Not Persist",
		"character_ids":    []string{char.ID, "missing-character"},
	}, nil); code != http.StatusNotFound {
		t.Fatalf("expected 404 for nonexistent character, got %d", code)
	}

	var afterFailedPatch struct {
		Room domain.Room `json:"room"`
	}
	_ = doJSON(h, http.MethodGet, "/api/v1/rooms/"+created.Room.ID, nil, &afterFailedPatch)
	if afterFailedPatch.Room.Title != "Original Title" || afterFailedPatch.Room.Version != created.Room.Version {
		t.Fatalf("expected transactional rollback on failed PATCH, got %+v", afterFailedPatch.Room)
	}

	// Seed an orphan running turn, close App, and verify reopening recovers it.
	if _, _, err := a.RDB().Turns().CreateOrGetIdempotent(t.Context(), domain.Turn{
		ID:        "app-orphan-turn",
		RoomID:    created.Room.ID,
		RequestID: "app-orphan-req",
		InputHash: "h1",
		Status:    domain.TurnStatusRunning,
	}); err != nil {
		t.Fatal(err)
	}
	if err := a.Close(context.Background()); err != nil {
		t.Fatal(err)
	}

	a2, err := app.Open(t.Context(), app.Options{DataDir: dataDir, ListenOverride: "127.0.0.1:0"})
	if err != nil {
		t.Fatalf("reopen App: %v", err)
	}
	defer func() { _ = a2.Close(context.Background()) }()

	var reloaded struct {
		Turns []domain.Turn `json:"turns"`
	}
	if code := doJSON(a2.Handler(), http.MethodGet, "/api/v1/rooms/"+created.Room.ID, nil, &reloaded); code != http.StatusOK {
		t.Fatalf("get room after reopen = %d", code)
	}
	if len(reloaded.Turns) != 1 || reloaded.Turns[0].Status != domain.TurnStatusFailed || reloaded.Turns[0].ErrorCode != "interrupted" {
		t.Fatalf("expected orphan turn recovered to failed/interrupted on open, got %+v", reloaded.Turns)
	}
}

func TestOpenSeedsDefaultPersonaAndQuincyOnce(t *testing.T) {
	ctx := t.Context()
	dataDir := t.TempDir()

	a, err := app.Open(ctx, app.Options{DataDir: dataDir, ListenOverride: "127.0.0.1:0"})
	if err != nil {
		t.Fatalf("app.Open: %v", err)
	}
	h := a.Handler()

	doJSON := func(handler http.Handler, method, path string, wantCode int, out any) {
		t.Helper()
		req := httptest.NewRequest(method, path, nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != wantCode {
			t.Fatalf("%s %s = %d, want %d: %s", method, path, rec.Code, wantCode, rec.Body.String())
		}
		if out != nil {
			if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
				t.Fatalf("decode %s %s: %v", method, path, err)
			}
		}
	}

	var personas struct {
		Items []domain.Persona `json:"items"`
	}
	doJSON(h, http.MethodGet, "/api/v1/personas", http.StatusOK, &personas)
	if len(personas.Items) != 1 {
		t.Fatalf("personas count = %d, want 1", len(personas.Items))
	}
	if personas.Items[0].ID != "default-persona" || personas.Items[0].Name != "User" || !personas.Items[0].IsDefault {
		t.Fatalf("unexpected seeded persona: %+v", personas.Items[0])
	}

	var chars struct {
		Items []domain.Character `json:"items"`
	}
	doJSON(h, http.MethodGet, "/api/v1/characters", http.StatusOK, &chars)
	if len(chars.Items) != 1 {
		t.Fatalf("characters count = %d, want 1", len(chars.Items))
	}
	quincy := chars.Items[0]
	if quincy.ID != "default-character-quincy" || quincy.Name != "Quincy" || quincy.Personality == "" || len(quincy.Values) == 0 || quincy.ModelPrefs != nil {
		t.Fatalf("unexpected seeded character Quincy: %+v", quincy)
	}

	// Deleting seeded defaults must persist across restarts even if marker is removed.
	doJSON(h, http.MethodDelete, "/api/v1/personas/"+personas.Items[0].ID, http.StatusNoContent, nil)
	doJSON(h, http.MethodDelete, "/api/v1/characters/"+quincy.ID, http.StatusNoContent, nil)
	if err := a.Close(ctx); err != nil {
		t.Fatal(err)
	}

	a2, err := app.Open(ctx, app.Options{DataDir: dataDir, ListenOverride: "127.0.0.1:0"})
	if err != nil {
		t.Fatalf("reopen App: %v", err)
	}
	doJSON(a2.Handler(), http.MethodGet, "/api/v1/personas", http.StatusOK, &personas)
	doJSON(a2.Handler(), http.MethodGet, "/api/v1/characters", http.StatusOK, &chars)
	if len(personas.Items) != 0 || len(chars.Items) != 0 {
		t.Fatalf("expected deleted defaults to stay deleted on restart; personas=%d chars=%d", len(personas.Items), len(chars.Items))
	}
	if err := a2.Close(ctx); err != nil {
		t.Fatal(err)
	}

	_ = os.Remove(filepath.Join(dataDir, ".defaults_seeded"))
	a3, err := app.Open(ctx, app.Options{DataDir: dataDir, ListenOverride: "127.0.0.1:0"})
	if err != nil {
		t.Fatalf("reopen App without marker: %v", err)
	}
	defer func() { _ = a3.Close(ctx) }()
	doJSON(a3.Handler(), http.MethodGet, "/api/v1/personas", http.StatusOK, &personas)
	doJSON(a3.Handler(), http.MethodGet, "/api/v1/characters", http.StatusOK, &chars)
	if len(personas.Items) != 0 || len(chars.Items) != 0 {
		t.Fatalf("expected soft-deleted PK protection without marker; personas=%d chars=%d", len(personas.Items), len(chars.Items))
	}
}

func TestOpenSkipsDefaultSeedWhenExistingDataPresent(t *testing.T) {
	ctx := t.Context()
	dataDir := t.TempDir()
	dbPath := config.Default().Storage.RDB.SQLitePath
	if !filepath.IsAbs(dbPath) {
		dbPath = filepath.Join(dataDir, dbPath)
	}
	rdb, err := sqlite.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("sqlite.Open: %v", err)
	}
	if _, err := rdb.Characters().Create(ctx, domain.Character{Name: "Existing"}); err != nil {
		t.Fatalf("seed existing character: %v", err)
	}
	if err := rdb.Close(); err != nil {
		t.Fatal(err)
	}

	a, err := app.Open(ctx, app.Options{DataDir: dataDir, ListenOverride: "127.0.0.1:0"})
	if err != nil {
		t.Fatalf("app.Open: %v", err)
	}
	defer func() { _ = a.Close(ctx) }()

	personas, err := a.RDB().Personas().List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	chars, err := a.RDB().Characters().List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(personas) != 0 {
		t.Fatalf("expected 0 personas for existing DB, got %+v", personas)
	}
	if len(chars) != 1 || chars[0].Name != "Existing" {
		t.Fatalf("expected only Existing character, got %+v", chars)
	}
}
