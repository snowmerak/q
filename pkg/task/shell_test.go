package task

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

type shellReply struct {
	ID                    string `json:"command_id"`
	Status, Output, Error string
	Done                  bool
	Exit                  int `json:"exit_code"`
}

func shellTestCall(t *testing.T, ctx context.Context, r *Registry, dir, name string, args map[string]any) shellReply {
	t.Helper()
	b, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	out, err := r.Execute(ctx, CallContext{WorkDir: dir, AllowedRoots: []string{dir}}, name, string(b))
	var got shellReply
	if err != nil || out.IsError || json.Unmarshal([]byte(out.Content), &got) != nil || got.ID == "" || out.Command == nil || out.Command.ID != got.ID || out.Command.Done != got.Done || out.Command.ExitCode != got.Exit || out.Command.Failed != (got.Error != "") {
		t.Fatalf("%s: %+v %v", name, out, err)
	}
	return got
}

func TestCommandInlineCompletion(t *testing.T) {
	dir := t.TempDir()
	m := NewCommandManager(0)
	defer m.Close()
	r := NewRegistry(RegistryDeps{Commands: m})
	for _, code := range []int{0, 7} {
		args := map[string]any{"command": "echo quick"}
		if code != 0 {
			args["async"] = false
			args["command"] = "echo quick; exit 7"
		}
		start := time.Now()
		got := shellTestCall(t, t.Context(), r, dir, "run_command", args)
		t.Logf("exit %d returned after %v", code, time.Since(start))
		if !got.Done || got.Status != "completed" || got.Exit != code || (got.Error != "") != (code != 0) || strings.TrimSpace(got.Output) != "quick" {
			t.Fatal(got)
		}
		status := map[string]any{"command_id": got.ID}
		if next := shellTestCall(t, t.Context(), r, dir, "cmd_status", status); next.Output != "" {
			t.Fatal("duplicate output", next)
		}
		status["offset"] = 0
		if replay := shellTestCall(t, t.Context(), r, dir, "cmd_status", status); replay.Output != got.Output {
			t.Fatal("cannot reread", replay)
		}
	}
}

func TestCommandHandoff(t *testing.T) {
	for _, mode := range []string{"auto", "async"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			m := NewCommandManager(15 * time.Second)
			defer m.Close()
			r := NewRegistry(RegistryDeps{Commands: m})
			cmd := "echo start; echo once >> count; while [ ! -f release ]; do sleep 0.05; done; echo finish"
			if runtime.GOOS == "windows" {
				cmd = "Write-Output start; Add-Content count once -Encoding Ascii; while (!(Test-Path release)) { Start-Sleep -Milliseconds 50 }; Write-Output finish"
			}
			args := map[string]any{"command": cmd}
			if mode == "async" {
				args["async"] = true
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			start := time.Now()
			got := shellTestCall(t, ctx, r, dir, "run_command", args)
			elapsed := time.Since(start)
			cancel() // After handoff the original call no longer owns the job.
			t.Logf("%s returned after %v", mode, elapsed)
			if got.Done || got.Status != "running" || got.Output != "" || (mode == "auto") != (elapsed >= shellForegroundWait) {
				t.Fatal(got, elapsed)
			}
			if err := os.WriteFile(filepath.Join(dir, "release"), nil, 0600); err != nil {
				t.Fatal(err)
			}
			result := shellTestCall(t, t.Context(), r, dir, "wait", map[string]any{"command_id": got.ID, "seconds": 10})
			if !result.Done || result.ID != got.ID || result.Exit != 0 || strings.Join(strings.Fields(result.Output), " ") != "start finish" {
				t.Fatal(result)
			}
			data, err := os.ReadFile(filepath.Join(dir, "count"))
			if err != nil || strings.TrimSpace(string(data)) != "once" {
				t.Fatal("command ran more than once or not at all", err, string(data))
			}
		})
	}
}

func TestCommandCancelBeforeHandoff(t *testing.T) {
	dir := t.TempDir()
	m := NewCommandManager(30 * time.Second)
	defer m.Close()
	cmd := "sleep 20"
	if runtime.GOOS == "windows" {
		cmd = "Start-Sleep -Seconds 20"
	}
	job, err := m.startJob(t.Context(), cmd, dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if out := job.launchResult(ctx, false); !out.IsError || out.Content != context.Canceled.Error() {
		t.Fatal(out)
	}
	select {
	case <-job.doneCh:
		if !job.done || job.errText == "" {
			t.Fatal("missing cancellation status")
		}
	default:
		t.Fatal("returned before process exit")
	}
	r := NewRegistry(RegistryDeps{Commands: m})
	got := shellTestCall(t, t.Context(), r, dir, "run_command", map[string]any{"command": cmd, "timeout_ms": 150})
	if !got.Done || got.Error != context.DeadlineExceeded.Error() {
		t.Fatal("execution deadline ignored", got)
	}
}
