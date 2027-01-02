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

func TestShellWorkingDirectoryGuard(t *testing.T) {
	dir := t.TempDir()
	project := filepath.Join(dir, "project")
	data := filepath.Join(project, "qdata")
	if err := os.MkdirAll(data, 0700); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	mgr := task.NewCommandManager(0)
	defer mgr.Close()
	reg := task.NewRegistry(task.RegistryDeps{Commands: mgr})
	call := task.CallContext{AllowedRoots: []string{project}, WorkDir: project, DataDir: data}
	paths := []string{outside, "..", data}
	if err := os.Symlink(outside, filepath.Join(project, "link")); err == nil {
		paths = append(paths, "link")
	}
	for _, cwd := range paths {
		out, err := reg.Execute(t.Context(), call, "run_command", `{"command":"echo no","cwd":`+jsonQuote(cwd)+`}`)
		if err != nil || !out.IsError || out.Command != nil {
			t.Fatalf("accepted cwd %q: %+v, %v", cwd, out, err)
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
	bigText := strings.Repeat("hello-loom-output\n", 1200)
	var lastBrowserCmd string
	var lastBrowserArgs []string
	browserCtrl := task.NewBrowserController(func() config.BrowserControlConfig { return browserCfg }, func(_ context.Context, cmd string, args []string) (string, error) {
		lastBrowserCmd = cmd
		lastBrowserArgs = args
		if args[len(args)-1] == "large" {
			return bigText, nil
		}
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
	// Large browser results exercise the same registry-wide Loom spill path.

	out, _ := reg.Execute(ctx, call, "browser_run", `{"args":["large"]}`)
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
	outCmd, _ := reg.Execute(ctx, call, "run_command", `{"async":true,"command":`+jsonQuote(shellCmd)+`}`)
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

	// Shell command with explicit cwd outside DataDir must succeed when allowed_roots is empty.
	cmdStr := "echo anywhere-ok"
	if goruntime.GOOS == "windows" {
		cmdStr = "Write-Output 'anywhere-ok'"
	}
	outCmd, _ := reg.Execute(t.Context(), call, "run_command", `{"async":true,"command":`+jsonQuote(cmdStr)+`,"cwd":`+jsonQuote(anywhere)+`}`)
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

	// Default run_command cwd uses project work directory.
	pwdCmd := "pwd"
	if goruntime.GOOS == "windows" {
		pwdCmd = "(Get-Location).Path"
	}
	outCmd, _ := reg.Execute(t.Context(), call, "run_command", `{"async":true,"command":`+jsonQuote(pwdCmd)+`}`)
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

}
