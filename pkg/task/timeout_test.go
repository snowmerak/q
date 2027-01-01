package task

import (
	"context"
	"testing"
	"time"

	"github.com/snowmerak/q/v3/pkg/app/config"
)

func TestToolExecutionTimeouts(t *testing.T) {
	const want = 30 * time.Minute
	if got := NewCommandManager(0).defaultTimeout; got != want {
		t.Fatalf("default shell timeout %v", got)
	}
	if got := NewCommandManager(time.Hour).defaultTimeout; got != time.Hour {
		t.Fatalf("custom shell timeout %v", got)
	}
	hc, err := (&mcpEntry{}).httpClient()
	if err != nil {
		t.Fatal(err)
	}
	if hc.Timeout != want {
		t.Fatalf("MCP transport timeout %v", hc.Timeout)
	}
	var deadline time.Time
	browser := NewBrowserController(func() config.BrowserControlConfig {
		return config.BrowserControlConfig{Enabled: true}
	}, func(ctx context.Context, _ string, _ []string) (string, error) {
		deadline, _ = ctx.Deadline()
		return "ok", nil
	})
	r := NewRegistry(RegistryDeps{Browser: browser})
	run := func(ctx context.Context) {
		t.Helper()
		deadline = time.Time{}
		got, err := r.Execute(ctx, CallContext{}, "browser_run", `{"args":["status"]}`)
		if err != nil || got.IsError {
			t.Fatalf("browser dispatch: %v %v", got, err)
		}
	}
	start := time.Now()
	run(t.Context())
	if deadline.Before(start.Add(want)) || deadline.After(time.Now().Add(want)) {
		t.Fatalf("browser timeout %v", deadline.Sub(start))
	}
	earlier := time.Now().Add(time.Minute)
	ctx, cancel := context.WithDeadline(t.Context(), earlier)
	defer cancel()
	run(ctx)
	if !deadline.Equal(earlier) {
		t.Fatal("caller deadline ignored")
	}
}
