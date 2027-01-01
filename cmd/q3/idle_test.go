package main

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/snowmerak/q/v3/internal/q3"
	llm "github.com/snowmerak/q/v3/pkg/llm"
)

type blockedReview chan struct{}

func (b blockedReview) Chat(ctx context.Context, _ llm.ChatRequest) (*llm.ChatResponse, error) {
	close(b)
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestInputPreemptsReview(t *testing.T) {
	dir := t.TempDir()
	st, err := q3.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	a, err := st.Create("local")
	if err != nil {
		t.Fatal(err)
	}
	s, err := a.Session("", "")
	if err != nil {
		t.Fatal(err)
	}
	s.OpenEvents = []q3.Event{{Turn: "t", User: "work", End: 2}}
	started := make(blockedReview)
	loop := &q3.Loop{State: st, Agent: a, Session: s, ReviewModel: "memory", Client: started}
	quick := func(string) (string, error) { return "ready", nil }
	for _, delay := range []time.Duration{0, time.Hour} {
		if _, err = idlePrompt(t.Context(), loop, delay, quick, io.Discard); err != nil || len(s.OpenEvents) != 1 {
			t.Fatal("unexpected work", err)
		}
	}
	ask := func(string) (string, error) {
		select {
		case <-started:
			return "next", nil
		case <-time.After(5 * time.Second):
			return "", io.ErrNoProgress
		}
	}
	input, err := idlePrompt(t.Context(), loop, time.Millisecond, ask, io.Discard)
	if err != nil || input != "next" {
		t.Fatal(input, err)
	}
	loaded, err := q3.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range []*q3.Agent{a, loaded.Agents[0]} {
		jobs := a.Learning.Queue
		if len(jobs) != 1 || jobs[0].Calls != 1 || jobs[0].Failures != 0 || jobs[0].Extracted || jobs[0].Boundary != "idle" || len(a.Learning.History) != 0 {
			t.Fatal("lost checkpoint", jobs)
		}
	}
}
