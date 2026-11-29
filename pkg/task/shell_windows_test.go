//go:build windows

package task

import (
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestWindowsShellAndSubprocessHideConsoleWindow(t *testing.T) {
	cmd := exec.Command("powershell", "-NoProfile", "-Command", "Write-Output ok")
	configureShellCmd(cmd)
	if cmd.SysProcAttr == nil || !cmd.SysProcAttr.HideWindow {
		t.Fatalf("expected HideWindow=true, got %+v", cmd.SysProcAttr)
	}
	if cmd.SysProcAttr.CreationFlags&createNoWindow == 0 {
		t.Fatalf("expected CREATE_NO_WINDOW flag, got 0x%x", cmd.SysProcAttr.CreationFlags)
	}

	sub := exec.Command("cmd", "/c", "echo ok")
	hideSubprocessWindow(sub)
	if sub.SysProcAttr == nil || !sub.SysProcAttr.HideWindow || sub.SysProcAttr.CreationFlags&createNoWindow == 0 {
		t.Fatalf("hideSubprocessWindow did not set expected flags: %+v", sub.SysProcAttr)
	}

	mgr := NewCommandManager(5 * time.Second)
	defer mgr.Close()
	id, err := mgr.Start(t.Context(), "Write-Output 'hidden-window-ok'", t.TempDir(), 5*time.Second)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	job, err := mgr.WaitJob(t.Context(), id, 5*time.Second)
	if err != nil {
		t.Fatalf("WaitJob: %v", err)
	}
	chunk, _, done, exitCode, errText, _ := job.snapshot(0)
	if !done || exitCode != 0 || errText != "" || !strings.Contains(chunk, "hidden-window-ok") {
		t.Fatalf("unexpected job result: done=%v exit=%d err=%q chunk=%q", done, exitCode, errText, chunk)
	}
}
