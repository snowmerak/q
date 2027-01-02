package q3

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/snowmerak/q/v3/pkg/app/config"
	"github.com/snowmerak/q/v3/pkg/llm/decisions"
	"github.com/snowmerak/q/v3/pkg/task"
)

func TestToolApprovalModes(t *testing.T) {
	l := testLoop(t)
	l.Session.Project = t.TempDir()
	manager := task.NewCommandManager(0)
	defer manager.Close()
	l.Tools = task.NewRegistry(task.RegistryDeps{Commands: manager})
	cfg := config.Default()
	cfg.Q3 = &config.Q3Config{}
	l.ConfigureModels(cfg, "")
	prompts := 0
	l.Approve = func(name, args string) (bool, error) {
		prompts++
		return name == "cmd_status", nil
	}
	invoke := func(name, args string) (string, error) {
		return l.invoke(t.Context(), calls(name, args).ToolCalls[0], "check", true)
	}
	if _, err := invoke("task_start", `{"objective":"check"}`); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := invoke("cmd_status", `{"command_id":"unknown"}`); err != nil {
			t.Fatal(err)
		}
	}
	write := `{"command":"printf done > note.txt"}`
	if runtime.GOOS == "windows" {
		write = `{"command":"[IO.File]::WriteAllText((Join-Path (Get-Location) note.txt), 'done')"}`
	}
	path := filepath.Join(l.Session.Project, "note.txt")
	if _, err := invoke("run_command", write); err == nil {
		t.Fatal("expected denial")
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) || prompts != 3 {
		t.Fatalf("denied write stat %v, prompts %d", err, prompts)
	}
	cfg.Q3.ToolApproval = "always"
	l.ConfigureModels(cfg, "")
	if result, err := invoke("run_command", write); err != nil || strings.HasPrefix(result, "tool failed") {
		t.Fatalf("write: %q %v", result, err)
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != "done" {
		t.Fatalf("file: %q %v", b, err)
	}
	if result, err := invoke("run_command", `{"cwd":"..","command":"echo no"}`); err == nil && !strings.HasPrefix(result, "tool failed") {
		t.Fatalf("escaped project: %q", result)
	}
	l.Ask = func(q string) (string, error) { return "answer", nil }
	if result, err := invoke("ask_to_user", `{"question":"which?"}`); err != nil || result != "answer" {
		t.Fatal("user question skipped")
	}
	if _, err := invoke("task_complete", `{"summary":"ok","outcome":"succeeded","reply":"done"}`); err != nil {
		t.Fatal(err)
	}
	if _, err := invoke("run_command", write); err == nil || prompts != 3 {
		t.Fatalf("task boundary: %v, prompts %d", err, prompts)
	}
	cfg.Q3.ToolApproval = "sometimes"
	if ValidateConfig(cfg) == nil {
		t.Fatal("accepted unknown mode")
	}
}

func TestToolAutoGuard(t *testing.T) {
	t.Setenv("Q3_DECISIONS", "")
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if r.URL.Path != "/v1/decisions" || !strings.Contains(string(b), "custom") || !strings.Contains(string(b), "note.txt") || !strings.Contains(string(b), "run_command") {
			t.Errorf("unexpected request %s %s", r.URL.Path, b)
		}
		var probability float64
		switch requests.Add(1) {
		case 1:
			probability = 0.93
		case 2:
			probability = 0.79
		default:
			http.Error(w, "unavailable", 503)
			return
		}
		fmt.Fprintf(w, `{"model":"custom","usage":{"input_tokens":12,"output_tokens":3},"answers":[{"name":"allow","type":"predicate","probability":%v}]}`, probability)
	}))
	defer srv.Close()
	cfg := config.Default()
	cfg.Q3 = &config.Q3Config{ToolApproval: "auto"}
	cfg.Decisions = decisions.Config{
		Providers:      []decisions.ProviderConfig{{ID: "guard", Protocol: "openai", BaseURL: srv.URL + "/v1"}},
		DefaultModelID: "guard/default",
	}
	l := testLoop(t)
	l.Agent.Models.Decisions = "guard/custom"
	l.ConfigureModels(cfg, "")
	prompts := 0
	l.Approve = func(name, args string) (bool, error) {
		prompts++
		return prompts == 2, nil
	}
	check := func(ctx context.Context, user string) error {
		return l.authorize(ctx, task.ToolSpec{Name: "run_command", Risk: task.RiskExec}, `{"command":"cat note.txt"}`, user)
	}
	invalid := calls("remember", `{"key":"editing_style","basis":"explicit","value":"short","quote":"short"}`).ToolCalls[0]
	if _, err := l.invoke(t.Context(), invalid, "short", true); err == nil || requests.Load() != 0 || prompts != 0 {
		t.Fatal("invalid memory reached auto guard or approval")
	}
	for i, want := range []bool{true, false, true} {
		if err := check(t.Context(), "read my note"); (err == nil) != want || prompts != i {
			t.Fatalf("step %d: prompts %d, error %v", i, prompts, err)
		}
	}
	n := requests.Load()
	if check(t.Context(), strings.Repeat("x", 16385)) == nil || check(t.Context(), "") == nil {
		t.Fatal("approved with insufficient evidence")
	}
	t.Setenv("Q3_DECISIONS", "off")
	l.ConfigureModels(cfg, "")
	if check(t.Context(), "read my note") == nil || requests.Load() != n || prompts != 5 {
		t.Fatalf("unexpected dispatch, requests %d prompts %d", requests.Load(), prompts)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if !errors.Is(check(ctx, "read"), context.Canceled) || prompts != 5 {
		t.Fatal("canceled call asked for permission")
	}
}

func TestACPToolApproval(t *testing.T) {
	for _, mode := range []string{"request", "auto", "always"} {
		g := toolGuard{mode: mode}
		asked := false
		allow := g.acp("read", func(context.Context, string) bool { asked = true; return false })
		if allow(t.Context(), "read") != (mode == "always") || asked != (mode != "always") {
			t.Fatalf("mode %s, asked %v", mode, asked)
		}
	}
}
