package task_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"
	"time"

	"github.com/snowmerak/q/v3/pkg/app/config"
	"github.com/snowmerak/q/v3/pkg/storage/blob/localfs"
	"github.com/snowmerak/q/v3/pkg/storage/rdb/sqlite"
	"github.com/snowmerak/q/v3/pkg/task"
)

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
	_ = os.WriteFile(filepath.Join(dataDir, "agents.json"), []byte("secret-db"), 0o600)
	_ = os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("outside"), 0o600)

	reg := task.NewRegistry(task.RegistryDeps{})
	call := task.CallContext{
		AllowedRoots: []string{workspace},
		DataDir:      dataDir,
	}

	// write_file -> read_file (LINE#HASH) -> edit_file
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
	for _, tc := range []struct{ name, raw string }{
		{"write_file", `{"path":"note.txt"}`},
		{"write_file", `{"path":"note.txt","content":null}`},
		{"edit_file", `{"path":"note.txt","start_anchor":"` + anchor2 + `"}`},
		{"edit_file", `{"path":"note.txt","start_anchor":"` + anchor2 + `","new_content":null}`},
	} {
		got, err := reg.Execute(t.Context(), call, tc.name, tc.raw)
		if err != nil || !got.IsError || !strings.Contains(got.Content, "content is required") {
			t.Fatalf("%s: %+v %v", tc.name, got, err)
		}
	}
	if got, err := os.ReadFile(filepath.Join(workspace, "note.txt")); err != nil || string(got) != "alpha\nbeta\ngamma" {
		t.Fatal("missing content changed the file", err)
	}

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
	out, _ = reg.Execute(t.Context(), call, "read_file", `{"path":"qdata/agents.json"}`)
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

func TestShellLoomAndBrowser(t *testing.T) {
	dir := t.TempDir()
	ctx := t.Context()

	rdb, err := sqlite.Open(ctx, filepath.Join(dir, "artifacts.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer rdb.Close()

	blobs, err := localfs.Open(filepath.Join(dir, "blobs"))
	if err != nil {
		t.Fatal(err)
	}
	defer blobs.Close()

	browserCfg := config.BrowserControlConfig{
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
	reg := task.NewRegistry(task.RegistryDeps{
		Loom:     loom,
		Commands: cmds,
		Browser:  browserCtrl,
	})

	workDir := filepath.Join(dir, "work")
	_ = os.MkdirAll(workDir, 0o755)
	call := task.CallContext{
		TurnID:       "t1",
		AllowedRoots: []string{workDir},
		DataDir:      filepath.Join(dir, "data"),
	}
	// Large output Loom spill + loom_inspect + loom_read + loom_eval + timeout
	bigText := strings.TrimRight(strings.Repeat(`{"line":"hello-loom"}`+"\n", 1200), "\n") // > 24 KiB (> 16 KiB)
	_ = os.WriteFile(filepath.Join(workDir, "big.txt"), []byte(bigText), 0o644)
	out, _ := reg.Execute(ctx, call, "read_file", `{"path":"big.txt"}`)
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

	// Async Shell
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

	// Browser controller switching (cdp-q-driver vs ego-browser)
	_, _ = reg.Execute(ctx, call, "browser_run", `{"args":["open","https://example.com"]}`)
	if lastBrowserCmd != "mock-cdp" || len(lastBrowserArgs) != 3 || lastBrowserArgs[0] != "cdp" {
		t.Fatalf("unexpected cdp browser dispatch: cmd=%q args=%v", lastBrowserCmd, lastBrowserArgs)
	}
	browserCfg.Preferred = "ego-browser"
	_, _ = reg.Execute(ctx, call, "browser_run", `{"args":["open","https://example.com"]}`)
	if lastBrowserCmd != "mock-ego" || lastBrowserArgs[0] != "--json" {
		t.Fatalf("unexpected ego-browser dispatch: cmd=%q args=%v", lastBrowserCmd, lastBrowserArgs)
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
	_ = os.WriteFile(filepath.Join(dataDir, "agents.json"), []byte("secret-db"), 0o600)
	_ = os.WriteFile(filepath.Join(dataDir, "config.json"), []byte(`{"version":3}`), 0o600)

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
	for _, internal := range []string{filepath.Join(dataDir, "agents.json"), filepath.Join(dataDir, "config.json")} {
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

func TestProjectWorkDirDefaultsAndSystemWideAccess(t *testing.T) {
	base := t.TempDir()
	projectDir := filepath.Join(base, "project")
	elsewhere := filepath.Join(base, "elsewhere")
	dataDir := filepath.Join(base, "qdata")
	for _, d := range []string{projectDir, elsewhere, dataDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	cmdMgr := task.NewCommandManager(10 * time.Second)
	t.Cleanup(cmdMgr.Close)
	reg := task.NewRegistry(task.RegistryDeps{Commands: cmdMgr})
	call := task.CallContext{
		AllowedRoots: nil,
		WorkDir:      projectDir,
		DataDir:      dataDir,
	}

	// Relative file ops resolve inside project work directory.
	out, err := reg.Execute(t.Context(), call, "write_file", `{"path":"notes/todo.txt","content":"check sensors"}`)
	if err != nil || out.IsError {
		t.Fatalf("relative write_file with WorkDir: %+v err=%v", out, err)
	}
	if _, err := os.Stat(filepath.Join(projectDir, "notes", "todo.txt")); err != nil {
		t.Fatalf("expected file inside projectDir, stat err: %v", err)
	}
	out, _ = reg.Execute(t.Context(), call, "read_file", `{"path":"notes/todo.txt"}`)
	if out.IsError || !strings.Contains(out.Content, "check sensors") {
		t.Fatalf("relative read_file with WorkDir: %+v", out)
	}

	// Default run_command cwd uses project work directory.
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
	if outWait.IsError || !strings.Contains(strings.ToLower(outWait.Content), strings.ToLower(filepath.Base(projectDir))) {
		t.Fatalf("expected run_command output in projectDir %q, got %+v", projectDir, outWait)
	}

	// Absolute path outside project work directory still works when AllowedRoots is empty.
	extFile := filepath.Join(elsewhere, "global.txt")
	out, _ = reg.Execute(t.Context(), call, "write_file", `{"path":`+jsonQuote(extFile)+`,"content":"anywhere ok"}`)
	if out.IsError {
		t.Fatalf("expected system-wide write_file outside projectDir to succeed: %+v", out)
	}
}
