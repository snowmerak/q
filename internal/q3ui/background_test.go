package q3ui

import (
	"testing"

	"github.com/snowmerak/q/v3/pkg/app/config"
)

func TestTrayContinuesTurnAndReviewsOnce(t *testing.T) {
	s := fixture(t, replies{
		call("ask_to_user", `{"question":"which?"}`),
		{Content: "done"}, {Content: "[]"},
	})
	s.cfg.Q3 = &config.Q3Config{IdleSeconds: 1}
	if s.HideToTray() {
		t.Fatal("cannot hide without tray")
	}
	s.EnableTray(false)
	defer s.Foreground()
	agent := run(t, s, request{Action: "create", Text: "probe"}).(data)["Agent"].(string)
	sent := run(t, s, request{Action: "send", Agent: agent, Text: "hello"}).(status)
	ask := until(t, s, func(st status) bool { return st.Prompt != nil })
	if !s.HideToTray() {
		t.Fatal("tray disabled")
	}
	got := run(t, s, request{Action: "idle", Agent: agent}).(status)
	if got.ID != sent.ID || got.Prompt != ask.Prompt || !got.Busy {
		t.Fatal("lost user prompt", got)
	}
	run(t, s, request{Action: "answer", Agent: agent, ID: ask.Prompt.ID, Text: "ok"})
	// No WebView request initiates this review.
	review := until(t, s, func(st status) bool { return st.Action == "idle" && !st.Busy })
	if review.Agent != agent {
		t.Fatal(review)
	}
	v := run(t, s, request{Action: "view", Agent: agent, Session: sent.Session}).(view)
	if v.Pending || len(v.Messages) != 2 || v.Messages[1].Text != "done" || v.CanLearn || v.Reviews != 1 {
		t.Fatal(v)
	}
	if got := run(t, s, request{Action: "revision"}).(data)["BackgroundReview"]; got != review.ID {
		t.Fatal(got)
	}
	if got := run(t, s, request{Action: "idle", Agent: agent}).(status); got.ID != review.ID || got.Busy {
		t.Fatal("replayed web timer", got)
	}
}

func TestTrayClosePolicyAndSelectedAgent(t *testing.T) {
	s := fixture(t, replies{{Content: "ok"}})
	s.cfg.Q3 = &config.Q3Config{IdleSeconds: 60, QuitOnClose: true}
	s.EnableTray(false)
	defer s.Foreground()
	if s.HideToTray() {
		t.Fatal("ignored quit on close")
	}
	s.cfg.Q3.QuitOnClose = false
	a := run(t, s, request{Action: "create", Text: "one"}).(data)["Agent"].(string)
	b := run(t, s, request{Action: "create", Text: "two"}).(data)["Agent"].(string)
	run(t, s, request{Action: "send", Agent: a, Text: "hello"})
	until(t, s, func(st status) bool { return !st.Busy })
	armed := func() bool { s.mu.Lock(); defer s.mu.Unlock(); return s.desktop.timer != nil }
	run(t, s, request{Action: "view", Agent: b})
	if !s.HideToTray() || armed() {
		t.Fatal("reviewing unselected agent")
	}
	s.Foreground()
	run(t, s, request{Action: "view", Agent: a})
	if !s.HideToTray() || !armed() {
		t.Fatal("missing idle timer")
	}
	s.Foreground()
	if armed() {
		t.Fatal("timer survived foreground")
	}
	s.cfg.Q3.IdleSeconds = 0
	if !s.HideToTray() || armed() {
		t.Fatal("idle disabled")
	}
}
