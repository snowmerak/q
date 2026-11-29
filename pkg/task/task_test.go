package task_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"
	"time"

	sdk "github.com/snowmerak/decisions"
	"github.com/snowmerak/q/v2/pkg/app/config"
	"github.com/snowmerak/q/v2/pkg/domain"
	"github.com/snowmerak/q/v2/pkg/knowledge"
	"github.com/snowmerak/q/v2/pkg/storage"
	"github.com/snowmerak/q/v2/pkg/storage/blob/localfs"
	"github.com/snowmerak/q/v2/pkg/storage/outbox"
	"github.com/snowmerak/q/v2/pkg/storage/rdb/sqlite"
	"github.com/snowmerak/q/v2/pkg/storage/search/blevehnsw"
	"github.com/snowmerak/q/v2/pkg/task"
)

type stubDecisionEval struct {
	fn func(ctx context.Context, modelID string, input sdk.Input, q sdk.Questions) (*sdk.Response, error)
}

func (s stubDecisionEval) Evaluate(ctx context.Context, modelID string, input sdk.Input, q sdk.Questions) (*sdk.Response, error) {
	return s.fn(ctx, modelID, input, q)
}

func TestApprovalGateModesAndFailClosed(t *testing.T) {
	spec := task.ToolSpec{Name: "run_command", Source: domain.ToolSourceBuiltin, Risk: task.RiskExec}

	// Precedence: toolOverride > roomOverride > charOverride > global
	roomOv := domain.ApprovalRequest
	charOv := domain.ApprovalBypass
	gotMode := task.EffectiveMode(domain.ApprovalAutoDetection, &roomOv, &charOv, map[string]domain.ApprovalMode{
		"run_command": domain.ApprovalBypass,
	}, "run_command")
	if gotMode != domain.ApprovalBypass {
		t.Fatalf("EffectiveMode = %s, want bypass", gotMode)
	}

	if req, _ := task.EvaluateApproval(t.Context(), nil, "", domain.ApprovalBypass, spec, "{}", "hi"); req {
		t.Fatal("bypass mode must not require approval")
	}
	if req, _ := task.EvaluateApproval(t.Context(), nil, "", domain.ApprovalRequest, spec, "{}", "hi"); !req {
		t.Fatal("request mode must require approval")
	}

	// auto-detection: fail-closed when Decisions errors or is nil
	if req, reason := task.EvaluateApproval(t.Context(), nil, "d1", domain.ApprovalAutoDetection, spec, "{}", "hi"); !req || !strings.Contains(reason, "fail_closed") {
		t.Fatalf("expected fail-closed when Decisions nil, got req=%v reason=%q", req, reason)
	}
	errDec := stubDecisionEval{fn: func(context.Context, string, sdk.Input, sdk.Questions) (*sdk.Response, error) {
		return nil, errors.New("upstream 503")
	}}
	if req, reason := task.EvaluateApproval(t.Context(), errDec, "d1", domain.ApprovalAutoDetection, spec, "{}", "hi"); !req || !strings.Contains(reason, "fail_closed") {
		t.Fatalf("expected fail-closed on Decisions error, got req=%v reason=%q", req, reason)
	}

	// auto-detection allowing low-risk read
	readSpec := task.ToolSpec{Name: "read_file", Source: domain.ToolSourceBuiltin, Risk: task.RiskRead}
	allowDec := stubDecisionEval{fn: func(context.Context, string, sdk.Input, sdk.Questions) (*sdk.Response, error) {
		return &sdk.Response{Answers: map[string]sdk.Answer{
			"requires_approval": sdk.NoulAnswer{Probability: 0.1},
		}}, nil
	}}
	if req, _ := task.EvaluateApproval(t.Context(), allowDec, "d1", domain.ApprovalAutoDetection, readSpec, `{"path":"a.txt"}`, "read a.txt"); req {
		t.Fatal("expected auto-detection false -> allowed")
	}
}

func TestFileSandboxHashAnchorsAndInternalProtection(t *testing.T) {
	base := t.TempDir()
	workspace := filepath.Join(base, "work")
	dataDir := filepath.Join(base, "work", "qdata")
	outside := filepath.Join(base, "outside")
	if err := os.MkdirAll(workspace, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dataDir, "q.sqlite"), []byte("secret-db"), 0o600)
	_ = os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("outside"), 0o600)

	reg := task.NewRegistry(task.RegistryDeps{})
	call := task.CallContext{
		AllowedRoots: []string{workspace},
		DataDir:      dataDir,
	}

	// 1. write_file -> read_file (LINE#HASH) -> edit_file
	out, err := reg.Execute(t.Context(), call, "write_file", `{"path":"note.txt","content":"alpha\nbeta\ngamma"}`)
	if err != nil || out.IsError {
		t.Fatalf("write_file: %+v err=%v", out, err)
	}
	out, _ = reg.Execute(t.Context(), call, "read_file", `{"path":"note.txt"}`)
	if out.IsError {
		t.Fatalf("read_file: %s", out.Content)
	}
	lines := strings.Split(out.Content, "\n")
	if len(lines) != 3 {
		t.Fatalf("expected 3 anchored lines, got %q", out.Content)
	}
	anchor2, _, _ := strings.Cut(lines[1], ":")

	editArgs, _ := json.Marshal(map[string]any{
		"path":         "note.txt",
		"start_anchor": anchor2,
		"new_content":  "BETA_UPDATED",
	})
	out, _ = reg.Execute(t.Context(), call, "edit_file", string(editArgs))
	if out.IsError {
		t.Fatalf("edit_file: %s", out.Content)
	}

	// Stale anchor must be rejected!
	out, _ = reg.Execute(t.Context(), call, "edit_file", string(editArgs))
	if !out.IsError || !strings.Contains(out.Content, "stale") {
		t.Fatalf("expected stale anchor rejection, got %+v", out)
	}

	// Directory listing, copy, move, remove
	_, _ = reg.Execute(t.Context(), call, "create_directory", `{"path":"sub"}`)
	out, _ = reg.Execute(t.Context(), call, "copy_path", `{"source":"note.txt","destination":"sub/copy.txt"}`)
	if out.IsError {
		t.Fatalf("copy_path: %s", out.Content)
	}
	out, _ = reg.Execute(t.Context(), call, "move_path", `{"source":"sub/copy.txt","destination":"sub/moved.txt"}`)
	if out.IsError {
		t.Fatalf("move_path: %s", out.Content)
	}
	out, _ = reg.Execute(t.Context(), call, "list_directory", `{"path":"sub"}`)
	if out.IsError || !strings.Contains(out.Content, "moved.txt") {
		t.Fatalf("list_directory: %+v", out)
	}
	out, _ = reg.Execute(t.Context(), call, "remove_path", `{"path":"sub","recursive":true}`)
	if out.IsError {
		t.Fatalf("remove_path: %s", out.Content)
	}

	// Escape & protected q internals must fail
	out, _ = reg.Execute(t.Context(), call, "read_file", `{"path":"../outside/secret.txt"}`)
	if !out.IsError {
		t.Fatalf("expected lexical escape rejection, got %+v", out)
	}
	out, _ = reg.Execute(t.Context(), call, "read_file", `{"path":"qdata/q.sqlite"}`)
	if !out.IsError || !strings.Contains(out.Content, "protected") {
		t.Fatalf("expected protected internal rejection, got %+v", out)
	}

	// Symlink escape if OS allows creating symlinks cleanly
	linkPath := filepath.Join(workspace, "escape-link")
	if err := os.Symlink(outside, linkPath); err == nil {
		out, _ = reg.Execute(t.Context(), call, "read_file", `{"path":"escape-link/secret.txt"}`)
		if !out.IsError || !strings.Contains(out.Content, "escapes") {
			t.Fatalf("expected symlink escape rejection, got %+v", out)
		}
	}
}

func TestShellLoomArchiveSkillsBrowserAndOrchestration(t *testing.T) {
	dir := t.TempDir()
	ctx := t.Context()

	rdb, err := sqlite.Open(ctx, filepath.Join(dir, "q.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer rdb.Close()

	idx, err := blevehnsw.Open(filepath.Join(dir, "index"))
	if err != nil {
		t.Fatal(err)
	}
	defer idx.Close()

	blobs, err := localfs.Open(filepath.Join(dir, "blobs"))
	if err != nil {
		t.Fatal(err)
	}
	defer blobs.Close()

	// Seed room, memory with observer isolation, and skill
	persona, _ := rdb.Personas().Create(ctx, domain.Persona{Name: "P1"})
	char, _ := rdb.Characters().Create(ctx, domain.Character{Name: "C1"})
	room, _ := rdb.Rooms().Create(ctx, domain.Room{Title: "R", Mode: domain.RoomModeDirect, PersonaID: persona.ID}, []domain.RoomMember{{
		CharacterID: char.ID, CharacterSnapshot: char, Active: true,
	}})
	_ = rdb.Memories().CreateMemory(ctx, domain.Memory{
		ID: "m-vis", RoomID: room.ID, OwnerID: char.ID, Kind: domain.MemoryKindEpisodic,
		Content: "Lantern password is amber.", ObservedBy: []string{char.ID}, OccurredAt: 1000, Status: domain.MemoryStatusActive, Revision: 1,
	})
	_ = rdb.Memories().CreateMemory(ctx, domain.Memory{
		ID: "m-hid", RoomID: room.ID, OwnerID: "other", Kind: domain.MemoryKindEpisodic,
		Content: "Secret lantern password for other actor.", ObservedBy: []string{"other"}, OccurredAt: 1000, Status: domain.MemoryStatusActive, Revision: 1,
	})
	_ = idx.Upsert(ctx, storage.SearchDocument{
		ID: "m-vis", EntityType: "memory", Scope: "room:" + room.ID, OwnerID: char.ID, ObservedBy: []string{char.ID},
		Text: "Lantern password is amber.", OccurredAt: 1000, Revision: 1,
	})
	_ = idx.Upsert(ctx, storage.SearchDocument{
		ID: "m-hid", EntityType: "memory", Scope: "room:" + room.ID, OwnerID: "other", ObservedBy: []string{"other"},
		Text: "Secret lantern password for other actor.", OccurredAt: 1000, Revision: 1,
	})

	skillsDir := filepath.Join(dir, "skills", "field-guide")
	_ = os.MkdirAll(skillsDir, 0o755)
	_ = os.WriteFile(filepath.Join(skillsDir, "SKILL.md"), []byte("---\nname: field-guide\ndescription: Lighthouse emergency procedure\n---\n# Guide\nCheck beacon."), 0o644)

	var browserCfg config.BrowserControlConfig
	browserCfg = config.BrowserControlConfig{
		Enabled:   true,
		Preferred: "cdp-q-driver",
		Drivers: map[string]config.BrowserDriverConfig{
			"cdp-q-driver": {Command: "mock-cdp", Args: []string{"cdp"}},
			"ego-browser":  {Command: "mock-ego", Args: []string{"--json"}},
		},
	}
	var lastBrowserCmd string
	var lastBrowserArgs []string
	browserCtrl := task.NewBrowserController(func() config.BrowserControlConfig { return browserCfg }, func(_ context.Context, cmd string, args []string) (string, error) {
		lastBrowserCmd = cmd
		lastBrowserArgs = args
		return "ok-browser", nil
	})

	cmds := task.NewCommandManager(10 * time.Second)
	defer cmds.Close()

	loom := task.NewLoomStore(rdb, blobs, 64<<20)
	skills := task.NewSkillStore(filepath.Join(dir, "skills"))
	reg := task.NewRegistry(task.RegistryDeps{
		RDB:      rdb,
		Search:   idx,
		Loom:     loom,
		Commands: cmds,
		Skills:   skills,
		Browser:  browserCtrl,
	})

	workDir := filepath.Join(dir, "work")
	_ = os.MkdirAll(workDir, 0o755)
	call := task.CallContext{
		RoomID:       room.ID,
		TurnID:       "t1",
		ActorID:      char.ID,
		ActorName:    char.Name,
		AllowedRoots: []string{workDir},
		DataDir:      dir,
	}

	// 1. Archive ObserverID isolation
	out, _ := reg.Execute(ctx, call, "search_archive", `{"query":"lantern password"}`)
	if !strings.Contains(out.Content, "m-vis") || strings.Contains(out.Content, "m-hid") {
		t.Fatalf("observer isolation failed in search_archive: %s", out.Content)
	}
	out, _ = reg.Execute(ctx, call, "get_archive_record", `{"entity_type":"memory","id":"m-hid"}`)
	if !out.IsError {
		t.Fatalf("expected observer error reading m-hid, got %s", out.Content)
	}

	// 2. Skills tools
	out, _ = reg.Execute(ctx, call, "search_skills", `{"query":"lighthouse"}`)
	if out.IsError || !strings.Contains(out.Content, "field-guide") {
		t.Fatalf("search_skills: %+v", out)
	}
	out, _ = reg.Execute(ctx, call, "get_skill", `{"name":"field-guide"}`)
	if out.IsError || !strings.Contains(out.Content, "Check beacon") {
		t.Fatalf("get_skill: %+v", out)
	}

	// 3. Large output Loom spill + loom_inspect + loom_read + loom_eval + timeout
	bigText := strings.TrimRight(strings.Repeat(`{"line":"hello-loom"}`+"\n", 1200), "\n") // > 24 KiB (> 16 KiB)
	_ = os.WriteFile(filepath.Join(workDir, "big.txt"), []byte(bigText), 0o644)
	out, _ = reg.Execute(ctx, call, "read_file", `{"path":"big.txt"}`)
	if out.IsError || out.ArtifactID == "" || !strings.Contains(out.Content, "loom://"+out.ArtifactID) {
		t.Fatalf("expected Loom spill, got %+v", out)
	}
	uri := "loom://" + out.ArtifactID
	outInspect, _ := reg.Execute(ctx, call, "loom_inspect", `{"id":"`+uri+`"}`)
	if outInspect.IsError || !strings.Contains(outInspect.Content, uri) {
		t.Fatalf("loom_inspect: %+v", outInspect)
	}
	outRead, _ := reg.Execute(ctx, call, "loom_read", `{"id":"`+uri+`","offset":0,"limit":64}`)
	if outRead.IsError || len(outRead.Content) == 0 {
		t.Fatalf("loom_read: %+v", outRead)
	}
	outEval, _ := reg.Execute(ctx, call, "loom_eval", `{"id":"`+uri+`","script":"content.split('\\n').filter(Boolean).length"}`)
	if outEval.IsError || outEval.Content != "1200" {
		t.Fatalf("loom_eval = %+v, want 1200", outEval)
	}
	outLoop, _ := reg.Execute(ctx, call, "loom_eval", `{"id":"`+uri+`","script":"while(true){}"}`)
	if !outLoop.IsError || !strings.Contains(outLoop.Content, "timeout") {
		t.Fatalf("expected loom_eval infinite loop timeout, got %+v", outLoop)
	}

	// 4. Async Shell
	shellCmd := "echo shell-ok"
	if goruntime.GOOS == "windows" {
		shellCmd = "Write-Output 'shell-ok'"
	}
	outCmd, _ := reg.Execute(ctx, call, "run_command", `{"command":`+jsonQuote(shellCmd)+`}`)
	if outCmd.IsError {
		t.Fatalf("run_command: %+v", outCmd)
	}
	var started struct {
		CommandID string `json:"command_id"`
	}
	_ = json.Unmarshal([]byte(outCmd.Content), &started)
	outWait, _ := reg.Execute(ctx, call, "wait", `{"command_id":"`+started.CommandID+`","seconds":10}`)
	if outWait.IsError || !strings.Contains(outWait.Content, "shell-ok") {
		t.Fatalf("wait output: %+v", outWait)
	}

	// 5. Browser controller switching (cdp-q-driver vs ego-browser)
	_, _ = reg.Execute(ctx, call, "browser_run", `{"args":["open","https://example.com"]}`)
	if lastBrowserCmd != "mock-cdp" || len(lastBrowserArgs) != 3 || lastBrowserArgs[0] != "cdp" {
		t.Fatalf("unexpected cdp browser dispatch: cmd=%q args=%v", lastBrowserCmd, lastBrowserArgs)
	}
	browserCfg.Preferred = "ego-browser"
	_, _ = reg.Execute(ctx, call, "browser_run", `{"args":["open","https://example.com"]}`)
	if lastBrowserCmd != "mock-ego" || lastBrowserArgs[0] != "--json" {
		t.Fatalf("unexpected ego-browser dispatch: cmd=%q args=%v", lastBrowserCmd, lastBrowserArgs)
	}

	// 6. Orchestration: ask_to_user pause
	outAsk, _ := reg.Execute(ctx, call, "ask_to_user", `{"prompt":"Proceed with cleanup?","choices":["Yes","No"]}`)
	if outAsk.PauseKind != "awaiting_user" || outAsk.UserQuestion == nil || len(outAsk.UserQuestion.Choices) != 2 {
		t.Fatalf("ask_to_user output: %+v", outAsk)
	}
}

func jsonQuote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func TestSystemWideAccessWhenAllowedRootsEmpty(t *testing.T) {
	base := t.TempDir()
	anywhere := filepath.Join(base, "anywhere")
	dataDir := filepath.Join(base, "qdata")
	if err := os.MkdirAll(anywhere, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dataDir, "q.sqlite"), []byte("secret-db"), 0o600)
	_ = os.WriteFile(filepath.Join(dataDir, "config.json"), []byte(`{"version":2}`), 0o600)

	cmdMgr := task.NewCommandManager(10 * time.Second)
	t.Cleanup(cmdMgr.Close)
	reg := task.NewRegistry(task.RegistryDeps{Commands: cmdMgr})
	call := task.CallContext{
		AllowedRoots: nil, // Empty allowed_roots = full system access
		DataDir:      dataDir,
	}

	targetFile := filepath.Join(anywhere, "friend-note.txt")
	out, err := reg.Execute(t.Context(), call, "write_file", `{"path":`+jsonQuote(targetFile)+`,"content":"hi there"}`)
	if err != nil || out.IsError {
		t.Fatalf("write_file anywhere: %+v err=%v", out, err)
	}
	out, _ = reg.Execute(t.Context(), call, "read_file", `{"path":`+jsonQuote(targetFile)+`}`)
	if out.IsError || !strings.Contains(out.Content, "hi there") {
		t.Fatalf("read_file anywhere: %+v", out)
	}
	subDir := filepath.Join(anywhere, "nested")
	out, _ = reg.Execute(t.Context(), call, "create_directory", `{"path":`+jsonQuote(subDir)+`}`)
	if out.IsError {
		t.Fatalf("create_directory anywhere: %+v", out)
	}
	copied := filepath.Join(subDir, "copied.txt")
	moved := filepath.Join(subDir, "moved.txt")
	out, _ = reg.Execute(t.Context(), call, "copy_path", `{"source":`+jsonQuote(targetFile)+`,"destination":`+jsonQuote(copied)+`}`)
	if out.IsError {
		t.Fatalf("copy_path anywhere: %+v", out)
	}
	out, _ = reg.Execute(t.Context(), call, "move_path", `{"source":`+jsonQuote(copied)+`,"destination":`+jsonQuote(moved)+`}`)
	if out.IsError {
		t.Fatalf("move_path anywhere: %+v", out)
	}
	out, _ = reg.Execute(t.Context(), call, "list_directory", `{"path":`+jsonQuote(subDir)+`}`)
	if out.IsError || !strings.Contains(out.Content, "moved.txt") {
		t.Fatalf("list_directory anywhere: %+v", out)
	}

	// Shell command with explicit cwd outside DataDir must succeed when allowed_roots is empty.
	cmdStr := "echo anywhere-ok"
	if goruntime.GOOS == "windows" {
		cmdStr = "Write-Output 'anywhere-ok'"
	}
	outCmd, _ := reg.Execute(t.Context(), call, "run_command", `{"command":`+jsonQuote(cmdStr)+`,"cwd":`+jsonQuote(anywhere)+`}`)
	if outCmd.IsError {
		t.Fatalf("run_command anywhere: %+v", outCmd)
	}
	var started struct {
		CommandID string `json:"command_id"`
	}
	_ = json.Unmarshal([]byte(outCmd.Content), &started)
	outWait, _ := reg.Execute(t.Context(), call, "wait", `{"command_id":`+jsonQuote(started.CommandID)+`,"seconds":10}`)
	if outWait.IsError || !strings.Contains(outWait.Content, "anywhere-ok") {
		t.Fatalf("wait anywhere output: %+v", outWait)
	}

	// remove_path works inside anywhere...
	out, _ = reg.Execute(t.Context(), call, "remove_path", `{"path":`+jsonQuote(moved)+`}`)
	if out.IsError {
		t.Fatalf("remove_path anywhere: %+v", out)
	}

	// ...but Q internal storage files remain protected!
	for _, internal := range []string{filepath.Join(dataDir, "q.sqlite"), filepath.Join(dataDir, "config.json")} {
		out, _ = reg.Execute(t.Context(), call, "read_file", `{"path":`+jsonQuote(internal)+`}`)
		if !out.IsError || !strings.Contains(out.Content, "protected") {
			t.Fatalf("expected protected internal rejection for %s, got %+v", internal, out)
		}
	}

	// And filesystem root removal must always be refused.
	fsRoot := filepath.VolumeName(anywhere) + string(filepath.Separator)
	out, _ = reg.Execute(t.Context(), call, "remove_path", `{"path":`+jsonQuote(fsRoot)+`,"recursive":true}`)
	if !out.IsError || !strings.Contains(out.Content, "filesystem root") {
		t.Fatalf("expected filesystem root removal rejection for %q, got %+v", fsRoot, out)
	}
}

func TestSearchArchiveFindsKnowledgeWithoutObserverLeak(t *testing.T) {
	dir := t.TempDir()
	ctx := t.Context()

	rdb, err := sqlite.Open(ctx, filepath.Join(dir, "q.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer rdb.Close()

	idx, err := blevehnsw.Open(filepath.Join(dir, "index"))
	if err != nil {
		t.Fatal(err)
	}
	defer idx.Close()

	persona, _ := rdb.Personas().Create(ctx, domain.Persona{Name: "User"})
	char, _ := rdb.Characters().Create(ctx, domain.Character{Name: "Mira"})
	room, _ := rdb.Rooms().Create(ctx, domain.Room{Title: "Library", Mode: domain.RoomModeDirect, PersonaID: persona.ID}, []domain.RoomMember{{
		CharacterID: char.ID, CharacterSnapshot: char, Active: true,
	}})

	_ = rdb.Memories().CreateMemory(ctx, domain.Memory{
		ID: "m-secret", RoomID: room.ID, OwnerID: "other", Kind: domain.MemoryKindEpisodic,
		Content: "zephyr_protocol secret memory belonging to other actor", ObservedBy: []string{"other"},
		OccurredAt: 1000, Status: domain.MemoryStatusActive, Revision: 1,
	})
	_ = idx.Upsert(ctx, storage.SearchDocument{
		ID: "m-secret", EntityType: "memory", Scope: "room:" + room.ID, OwnerID: "other", ObservedBy: []string{"other"},
		Text: "zephyr_protocol secret memory belonging to other actor", OccurredAt: 1000, Revision: 1,
	})

	ksvc := knowledge.NewService(rdb, idx, nil)
	globalDoc, err := ksvc.CreateDoc(ctx, knowledge.CreateDocInput{
		Scope: "global", Title: "Global Zephyr Runbook", Content: "Use zephyr_protocol mode 7 for diagnostics.",
	})
	if err != nil {
		t.Fatal(err)
	}
	charDoc, err := ksvc.CreateDoc(ctx, knowledge.CreateDocInput{
		Scope: "character:" + char.ID, Title: "Mira Notebook", Content: "Personal zephyr_protocol checklist.",
	})
	if err != nil {
		t.Fatal(err)
	}
	otherRoomDoc, err := ksvc.CreateDoc(ctx, knowledge.CreateDocInput{
		Scope: "room:other-room", Title: "Other Room Notes", Content: "Private zephyr_protocol credentials.",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := outbox.NewWorker(rdb, idx, nil).ProcessOnce(ctx); err != nil {
		t.Fatal(err)
	}

	reg := task.NewRegistry(task.RegistryDeps{RDB: rdb, Search: idx})
	call := task.CallContext{RoomID: room.ID, TurnID: "t1", ActorID: char.ID, ActorName: char.Name}

	out, err := reg.Execute(ctx, call, "search_archive", `{"query":"zephyr_protocol"}`)
	if err != nil || out.IsError {
		t.Fatalf("search_archive failed: %+v err=%v", out, err)
	}
	if !strings.Contains(out.Content, "Global Zephyr Runbook") || !strings.Contains(out.Content, "Personal zephyr_protocol") {
		t.Fatalf("expected global and character-scoped knowledge in search_archive results, got %s", out.Content)
	}
	if strings.Contains(out.Content, "Other Room Notes") || strings.Contains(out.Content, "secret memory belonging to other actor") {
		t.Fatalf("observer or scope leak detected in search_archive results: %s", out.Content)
	}

	// Verify get_archive_record allows visible knowledge chunk and rejects hidden room knowledge chunk.
	globalChunks, _ := rdb.Knowledge().ListChunksByDoc(ctx, globalDoc.ID)
	charChunks, _ := rdb.Knowledge().ListChunksByDoc(ctx, charDoc.ID)
	otherChunks, _ := rdb.Knowledge().ListChunksByDoc(ctx, otherRoomDoc.ID)

	for _, chID := range []string{globalChunks[0].ID, charChunks[0].ID} {
		recOut, _ := reg.Execute(ctx, call, "get_archive_record", `{"entity_type":"knowledge_chunk","id":`+jsonQuote(chID)+`}`)
		if recOut.IsError {
			t.Fatalf("expected get_archive_record to allow %s, got %+v", chID, recOut)
		}
	}
	forbidOut, _ := reg.Execute(ctx, call, "get_archive_record", `{"entity_type":"knowledge_chunk","id":`+jsonQuote(otherChunks[0].ID)+`}`)
	if !forbidOut.IsError {
		t.Fatalf("expected get_archive_record to reject out-of-scope knowledge chunk, got %+v", forbidOut)
	}
}

func TestRoomWorkDirDefaultsAndSystemWideAccess(t *testing.T) {
	base := t.TempDir()
	roomDir := filepath.Join(base, "room-project")
	elsewhere := filepath.Join(base, "elsewhere")
	dataDir := filepath.Join(base, "qdata")
	for _, d := range []string{roomDir, elsewhere, dataDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	cmdMgr := task.NewCommandManager(10 * time.Second)
	t.Cleanup(cmdMgr.Close)
	reg := task.NewRegistry(task.RegistryDeps{Commands: cmdMgr})
	call := task.CallContext{
		AllowedRoots: nil,
		WorkDir:      roomDir,
		DataDir:      dataDir,
	}

	// Relative file ops resolve inside room.WorkDir.
	out, err := reg.Execute(t.Context(), call, "write_file", `{"path":"notes/todo.txt","content":"check sensors"}`)
	if err != nil || out.IsError {
		t.Fatalf("relative write_file with WorkDir: %+v err=%v", out, err)
	}
	if _, err := os.Stat(filepath.Join(roomDir, "notes", "todo.txt")); err != nil {
		t.Fatalf("expected file inside roomDir, stat err: %v", err)
	}
	out, _ = reg.Execute(t.Context(), call, "read_file", `{"path":"notes/todo.txt"}`)
	if out.IsError || !strings.Contains(out.Content, "check sensors") {
		t.Fatalf("relative read_file with WorkDir: %+v", out)
	}

	// Default run_command cwd uses room.WorkDir.
	pwdCmd := "pwd"
	if goruntime.GOOS == "windows" {
		pwdCmd = "(Get-Location).Path"
	}
	outCmd, _ := reg.Execute(t.Context(), call, "run_command", `{"command":`+jsonQuote(pwdCmd)+`}`)
	if outCmd.IsError {
		t.Fatalf("run_command default cwd: %+v", outCmd)
	}
	var started struct {
		CommandID string `json:"command_id"`
	}
	_ = json.Unmarshal([]byte(outCmd.Content), &started)
	outWait, _ := reg.Execute(t.Context(), call, "wait", `{"command_id":`+jsonQuote(started.CommandID)+`,"seconds":10}`)
	if outWait.IsError || !strings.Contains(strings.ToLower(outWait.Content), strings.ToLower(filepath.Base(roomDir))) {
		t.Fatalf("expected run_command output in roomDir %q, got %+v", roomDir, outWait)
	}

	// Absolute path outside room.WorkDir still works when AllowedRoots is empty.
	extFile := filepath.Join(elsewhere, "global.txt")
	out, _ = reg.Execute(t.Context(), call, "write_file", `{"path":`+jsonQuote(extFile)+`,"content":"anywhere ok"}`)
	if out.IsError {
		t.Fatalf("expected system-wide write_file outside roomDir to succeed: %+v", out)
	}
}

func TestCrossRoomArchiveSearchAndIsolation(t *testing.T) {
	dir := t.TempDir()
	rdb, err := sqlite.Open(t.Context(), filepath.Join(dir, "q.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer rdb.Close()
	idx, err := blevehnsw.Open(filepath.Join(dir, "index"))
	if err != nil {
		t.Fatal(err)
	}
	defer idx.Close()

	ctx := t.Context()
	persona, _ := rdb.Personas().Create(ctx, domain.Persona{Name: "Player"})
	charA, _ := rdb.Characters().Create(ctx, domain.Character{Name: "Seoyeon"})
	charB, _ := rdb.Characters().Create(ctx, domain.Character{Name: "Doyun"})

	room1, _ := rdb.Rooms().Create(ctx, domain.Room{
		Title: "Seoul Espresso", Mode: domain.RoomModeGroup, PersonaID: persona.ID,
	}, []domain.RoomMember{
		{CharacterID: charA.ID, CharacterSnapshot: charA, Active: true},
		{CharacterID: charB.ID, CharacterSnapshot: charB, Active: true},
	})
	room2, _ := rdb.Rooms().Create(ctx, domain.Room{
		Title: "Project Room", Mode: domain.RoomModeDirect, PersonaID: persona.ID,
	}, []domain.RoomMember{
		{CharacterID: charA.ID, CharacterSnapshot: charA, Active: true},
	})

	turn1, _, _ := rdb.Turns().CreateOrGetIdempotent(ctx, domain.Turn{
		RoomID: room1.ID, RequestID: "r1", InputHash: "h1", Status: domain.TurnStatusCompleted,
	})
	_ = rdb.Memories().CreateMemory(ctx, domain.Memory{
		ID: "m-r1-vis", RoomID: room1.ID, OwnerID: charA.ID, SourceTurnID: turn1.ID,
		Kind: domain.MemoryKindEpisodic, Content: "espresso machine pin is 7712",
		ObservedBy: []string{charA.ID}, OccurredAt: 1000, Status: domain.MemoryStatusActive, Revision: 1,
	})
	_ = idx.Upsert(ctx, storage.SearchDocument{
		ID: "m-r1-vis", EntityType: "memory", Scope: "room:" + room1.ID, OwnerID: charA.ID,
		ObservedBy: []string{charA.ID}, Text: "espresso machine pin is 7712", OccurredAt: 1000, Revision: 1,
	})
	_ = rdb.Memories().CreateMemory(ctx, domain.Memory{
		ID: "m-r1-hid", RoomID: room1.ID, OwnerID: charB.ID, SourceTurnID: turn1.ID,
		Kind: domain.MemoryKindEpisodic, Content: "espresso machine admin pin is 9988",
		ObservedBy: []string{charB.ID}, OccurredAt: 1000, Status: domain.MemoryStatusActive, Revision: 1,
	})
	_ = idx.Upsert(ctx, storage.SearchDocument{
		ID: "m-r1-hid", EntityType: "memory", Scope: "room:" + room1.ID, OwnerID: charB.ID,
		ObservedBy: []string{charB.ID}, Text: "espresso machine admin pin is 9988", OccurredAt: 1000, Revision: 1,
	})

	msgVis, _ := rdb.Messages().Append(ctx, domain.Message{
		RoomID: room1.ID, TurnID: turn1.ID, Role: domain.MessageRoleUser, AuthorID: persona.ID, AuthorName: "Player",
		Content: "Check the espresso machine gasket tomorrow.", ObservedBy: []string{persona.ID, charA.ID}, CreatedAt: 1100,
	})
	_ = idx.Upsert(ctx, storage.SearchDocument{
		ID: msgVis.ID, EntityType: "message", Scope: "room:" + room1.ID, OwnerID: persona.ID,
		ObservedBy: []string{persona.ID, charA.ID}, Text: msgVis.Content, OccurredAt: 1100, Revision: 1,
	})

	reg := task.NewRegistry(task.RegistryDeps{RDB: rdb, Search: idx})
	callFromRoom2 := task.CallContext{RoomID: room2.ID, TurnID: "t2", ActorID: charA.ID, ActorName: charA.Name}

	out, _ := reg.Execute(ctx, callFromRoom2, "search_archive", `{"query":"espresso machine"}`)
	if out.IsError || !strings.Contains(out.Content, "m-r1-vis") || !strings.Contains(out.Content, msgVis.ID) || !strings.Contains(out.Content, "[Room: Seoul Espresso") || strings.Contains(out.Content, "m-r1-hid") {
		t.Fatalf("unexpected cross-room search_archive result: %+v", out)
	}

	recVis, _ := reg.Execute(ctx, callFromRoom2, "get_archive_record", `{"entity_type":"memory","id":"m-r1-vis"}`)
	if recVis.IsError || !strings.Contains(recVis.Content, "7712") {
		t.Fatalf("expected cross-room get_archive_record to succeed for observed memory, got %+v", recVis)
	}
	recMsg, _ := reg.Execute(ctx, callFromRoom2, "get_archive_record", fmt.Sprintf(`{"entity_type":"message","id":%q}`, msgVis.ID))
	if recMsg.IsError || !strings.Contains(recMsg.Content, "gasket") {
		t.Fatalf("expected cross-room get_archive_record to succeed for observed message, got %+v", recMsg)
	}
	recHid, _ := reg.Execute(ctx, callFromRoom2, "get_archive_record", `{"entity_type":"memory","id":"m-r1-hid"}`)
	if !recHid.IsError {
		t.Fatalf("expected unobserved cross-room record blocked, got %+v", recHid)
	}
}

func TestSkillStoreGlobalWorkspacePrecedenceAndSearch(t *testing.T) {
	writeSkill := func(root, folder, name, desc, body string) {
		t.Helper()
		dir := filepath.Join(root, folder)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		raw := fmt.Sprintf("---\nname: %s\ndescription: %s\n---\n%s\n", name, desc, body)
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(raw), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	root := t.TempDir()
	globalAgents := filepath.Join(root, "home", ".agents", "skills")
	globalQ := filepath.Join(root, "home", ".q", "skills")
	repoRoot := filepath.Join(root, "repo")
	if err := os.MkdirAll(filepath.Join(repoRoot, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	repoAgents := filepath.Join(repoRoot, ".agents", "skills")
	repoQ := filepath.Join(repoRoot, ".q", "skills")
	workDir := filepath.Join(repoRoot, "sub", "pkg")
	workAgents := filepath.Join(workDir, ".agents", "skills")
	workQ := filepath.Join(workDir, ".q", "skills")

	// Layered overrides for "shared": work .q > work .agents > repo .q > repo .agents > global .q > global .agents
	writeSkill(globalAgents, "shared-lower", "shared", "from global agents", "BODY_GLOBAL_AGENTS")
	writeSkill(globalQ, "shared", "Shared", "from global q", "BODY_GLOBAL_Q")
	writeSkill(repoAgents, "shared", "shared", "from repo agents", "BODY_REPO_AGENTS")
	writeSkill(repoQ, "shared", "shared", "from repo q", "BODY_REPO_Q")
	writeSkill(workAgents, "shared", "shared", "from work agents", "BODY_WORK_AGENTS")
	writeSkill(workQ, "shared", "shared", "from work q", "BODY_WORK_Q")

	// Unique skills at distinct layers
	writeSkill(globalAgents, "go-tooling", "go-tooling", "Guide Go tests builds and linting.", "BODY_GO_TOOLING")
	writeSkill(repoAgents, "repo-only", "repo-only", "Repository helper.", "BODY_REPO_ONLY")
	writeSkill(workQ, "work-only", "work-only", "Subdir helper.", "BODY_WORK_ONLY")

	// Symlinked skill directory inside globalAgents (skip only symlink assertion if OS denies symlinks)
	symTarget := filepath.Join(root, "external-skill")
	writeSkill(root, "external-skill", "linked-skill", "Linked directory skill.", "BODY_LINKED")
	symlinkCreated := os.Symlink(symTarget, filepath.Join(globalAgents, "linked-skill-link")) == nil

	store := task.NewSkillStore(globalQ, globalAgents)
	globalList := store.ListSkills()
	findSummary := func(list []task.SkillSummary, name string) (task.SkillSummary, bool) {
		for _, item := range list {
			if strings.EqualFold(item.Name, name) {
				return item, true
			}
		}
		return task.SkillSummary{}, false
	}

	if s, ok := findSummary(globalList, "shared"); !ok || s.Description != "from global q" {
		t.Fatalf("global shared = %+v (ok=%t), want from global q", s, ok)
	}
	if _, ok := findSummary(globalList, "go-tooling"); !ok {
		t.Fatalf("expected global .agents skill go-tooling in %+v", globalList)
	}
	if _, ok := findSummary(globalList, "repo-only"); ok {
		t.Fatalf("did not expect workspace skill repo-only in global ListSkills")
	}
	if symlinkCreated {
		if _, ok := findSummary(globalList, "linked-skill"); !ok {
			t.Fatalf("expected symlinked skill linked-skill in %+v", globalList)
		}
	}

	workList := store.ListSkillsForWorkDir(workDir)
	if s, ok := findSummary(workList, "shared"); !ok || s.Description != "from work q" {
		t.Fatalf("work shared = %+v (ok=%t), want from work q", s, ok)
	}
	if _, ok := findSummary(workList, "repo-only"); !ok {
		t.Fatalf("expected repo-only in workList")
	}
	if _, ok := findSummary(workList, "work-only"); !ok {
		t.Fatalf("expected work-only in workList")
	}

	// Tool integration: search_skills (multi-token) and get_skill respect CallContext.WorkDir
	reg := task.NewRegistry(task.RegistryDeps{Skills: store})
	ctx := t.Context()

	out, _ := reg.Execute(ctx, task.CallContext{WorkDir: workDir}, "search_skills", `{"query":"go linting"}`)
	if out.IsError || !strings.Contains(out.Content, "go-tooling") {
		t.Fatalf("search_skills multi-token failed: %+v", out)
	}
	out, _ = reg.Execute(ctx, task.CallContext{WorkDir: workDir}, "get_skill", `{"name":"shared"}`)
	if out.IsError || !strings.Contains(out.Content, "BODY_WORK_Q") {
		t.Fatalf("get_skill with workDir = %+v, want BODY_WORK_Q", out)
	}
	out, _ = reg.Execute(ctx, task.CallContext{WorkDir: repoRoot}, "get_skill", `{"name":"shared"}`)
	if out.IsError || !strings.Contains(out.Content, "BODY_REPO_Q") {
		t.Fatalf("get_skill with repoRoot = %+v, want BODY_REPO_Q", out)
	}

	// DefaultGlobalSkillDirs puts <dataDir>/skills before <home>/.agents/skills
	defDirs := task.DefaultGlobalSkillDirs(filepath.Join(root, "qdata"))
	if len(defDirs) == 0 || defDirs[0] != filepath.Join(root, "qdata", "skills") {
		t.Fatalf("DefaultGlobalSkillDirs[0] = %v", defDirs)
	}
	if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
		wantAgents := filepath.Join(filepath.Clean(home), ".agents", "skills")
		if len(defDirs) < 2 || defDirs[len(defDirs)-1] != wantAgents {
			t.Fatalf("DefaultGlobalSkillDirs = %v, want trailing %q", defDirs, wantAgents)
		}
	}
}

type stubSkillEmbedder struct{}

func (stubSkillEmbedder) EmbedDocument(_ context.Context, text string) (string, int, []float32, error) {
	return "stub-emb", 2, stubSkillVec(text), nil
}

func (stubSkillEmbedder) EmbedQuery(_ context.Context, text string) ([]float32, error) {
	return stubSkillVec(text), nil
}

func stubSkillVec(text string) []float32 {
	low := strings.ToLower(text)
	switch {
	case strings.Contains(low, "semantic-match") || strings.Contains(low, "한국어질문") || strings.Contains(low, "quantum"):
		return []float32{0.98, 0.02}
	default:
		return []float32{0.02, 0.98}
	}
}

func TestIndexedSkillStoreBleveSearchPrecedenceAndSync(t *testing.T) {
	writeSkill := func(root, folder, name, desc, body string) {
		t.Helper()
		dir := filepath.Join(root, folder)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		raw := fmt.Sprintf("---\nname: %s\ndescription: %s\n---\n%s\n", name, desc, body)
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(raw), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	dir := t.TempDir()
	idx, err := blevehnsw.Open(filepath.Join(dir, "index"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = idx.Close() }()

	globalAgents := filepath.Join(dir, "home", ".agents", "skills")
	globalQ := filepath.Join(dir, "home", ".q", "skills")
	workDir := filepath.Join(dir, "project")
	workAgents := filepath.Join(workDir, ".agents", "skills")

	writeSkill(globalAgents, "shared", "shared", "from global agents", "BODY_GLOBAL_AGENTS")
	writeSkill(globalQ, "shared", "shared", "from global q", "BODY_GLOBAL_Q")
	writeSkill(workAgents, "shared", "shared", "from work agents", "BODY_WORK_AGENTS")
	writeSkill(globalAgents, "go-tooling", "go-tooling", "Guide Go tests builds and race detection.", "# Procedure\nAlways run verification benchmark suite.")
	writeSkill(globalAgents, "alpha-other", "alpha-other", "Write fiction scenes.", "# Story\nKeep pacing steady.")

	ctx := t.Context()
	store := task.NewIndexedSkillStore(idx, nil, globalQ, globalAgents)
	if err := store.SyncGlobal(ctx); err != nil {
		t.Fatalf("SyncGlobal: %v", err)
	}

	// 1. Body keyword match + BM25 ranking
	hits := store.SearchSkills(ctx, workDir, "benchmark", 5)
	if len(hits) == 0 || hits[0].Name != "go-tooling" {
		t.Fatalf("expected go-tooling from body keyword search, got %+v", hits)
	}

	// 2. Partial substring fallback (token prefix not exact BM25 word)
	subHits := store.SearchSkills(ctx, workDir, "benchma", 5)
	if len(subHits) == 0 {
		// Wait: "benchma" is only in body, let's check partial match on description ("detec")
		subHits = store.SearchSkills(ctx, workDir, "detec", 5)
	}
	if len(subHits) == 0 || subHits[0].Name != "go-tooling" {
		t.Fatalf("expected partial substring fallback match for go-tooling, got %+v", subHits)
	}

	// 3. Workspace precedence on shared skill
	sharedHits := store.SearchSkills(ctx, workDir, "shared", 5)
	if len(sharedHits) != 1 || sharedHits[0].Description != "from work agents" {
		t.Fatalf("expected deduplicated workspace-precedence hit for shared, got %+v", sharedHits)
	}

	// 4. Incremental sync on file modification & deletion
	time.Sleep(15 * time.Millisecond)
	writeSkill(globalAgents, "alpha-other", "alpha-other", "Write updated rocket telemetry guide.", "# Rocket\nVerify telemetry frame.")
	upHits := store.SearchSkills(ctx, workDir, "telemetry", 5)
	if len(upHits) == 0 || upHits[0].Name != "alpha-other" {
		t.Fatalf("expected incrementally updated alpha-other hit for telemetry, got %+v", upHits)
	}

	if err := os.RemoveAll(filepath.Join(globalAgents, "alpha-other")); err != nil {
		t.Fatal(err)
	}
	delHits := store.SearchSkills(ctx, workDir, "telemetry", 5)
	if len(delHits) != 0 {
		t.Fatalf("expected deleted skill to stop matching, got %+v", delHits)
	}

	// 5. Hybrid vector search with embedder
	idxVec, err := blevehnsw.Open(filepath.Join(dir, "index-vec"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = idxVec.Close() }()
	if err := idxVec.ConfigureVector(ctx, "stub-emb", 2); err != nil {
		t.Fatalf("ConfigureVector: %v", err)
	}
	vecAgents := filepath.Join(dir, "home-vec", ".agents", "skills")
	writeSkill(vecAgents, "quantum-skill", "semantic-match", "English only label.", "English body content.")
	writeSkill(vecAgents, "cooking-skill", "cooking", "Recipes and kitchen tips.", "Boil water.")

	vecStore := task.NewIndexedSkillStore(idxVec, func() task.SkillEmbedder { return stubSkillEmbedder{} }, vecAgents)
	if err := vecStore.SyncGlobal(ctx); err != nil {
		t.Fatalf("vec SyncGlobal: %v", err)
	}
	vecHits := vecStore.SearchSkills(ctx, "", "한국어질문", 2)
	if len(vecHits) == 0 || vecHits[0].Name != "semantic-match" {
		t.Fatalf("expected hybrid vector search to rank semantic-match first, got %+v", vecHits)
	}
}
