package q3

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/snowmerak/q/v3/pkg/app/config"
	"github.com/snowmerak/q/v3/pkg/llm/decisions"
)

func preferenceServer(t *testing.T, l *Loop, mode string) *atomic.Int32 {
	t.Helper()
	t.Setenv("Q3_DECISIONS", "")
	var count atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count.Add(1)
		b, _ := io.ReadAll(r.Body)
		data := string(b)
		if !strings.Contains(data, "supported") || !strings.Contains(data, "agent-model") || !strings.Contains(data, "user_statement") || !strings.Contains(data, "quote") {
			t.Error(data)
		}
		if strings.Contains(data, "offline") {
			http.Error(w, "unavailable", 503)
			return
		}
		probability := 0.01
		if strings.Contains(data, "한 줄씩") && !strings.Contains(data, "Python") {
			probability = 0.95
		}
		fmt.Fprintf(w, `{"model":"agent-model","usage":{"input_tokens":2,"output_tokens":1},"answers":[{"name":"supported","type":"predicate","probability":%v}]}`, probability)
	}))
	t.Cleanup(server.Close)
	cfg := config.Default()
	cfg.Q3 = &config.Q3Config{ToolApproval: mode}
	cfg.Decisions = decisions.Config{Providers: []decisions.ProviderConfig{{ID: "judge", Protocol: "openai", BaseURL: server.URL + "/v1"}}, DefaultModelID: "judge/default"}
	l.Agent.Models.Decisions = "judge/agent-model"
	l.ConfigureModels(cfg, "mock/chat")
	return &count
}

func TestRememberPreferenceBeforeApproval(t *testing.T) {
	l := testLoop(t)
	count := preferenceServer(t, l, "ask")
	approvals := 0
	l.Approve = func(name, raw string) (bool, error) { approvals++; return true, nil }
	save := func(user, value, quote string) error {
		c := calls("remember", string(promptJSON(object{"key": "preference", "basis": "explicit", "value": value, "quote": quote})))
		_, err := l.invoke(l.Meter(t.Context()), c.ToolCalls[0], user, true)
		return err
	}
	if err := save("기억해", "Python으로 바꿔", "Python"); err == nil || count.Load() != 0 {
		t.Fatal("fabricated quote reached judge")
	}
	if err := save("그걸 가치관에 기억해", "Python으로 바꿔", "기억해"); !errors.Is(err, errUnsupportedPreference) {
		t.Fatal(err)
	}
	if err := save("offline", "x", "offline"); !errors.Is(err, errUncheckedPreference) {
		t.Fatal(err)
	}
	if approvals != 0 || len(l.Agent.Facts) != 0 {
		t.Fatal("premature approval or write")
	}
	l.Session.Clarifications = []string{"앞으로 한 줄씩 고쳐"}
	if err := save("수정해", "한 줄씩 교정", "한 줄씩 고쳐"); err != nil || approvals != 1 || l.Agent.Profile("general")["preference"] != "한 줄씩 교정" {
		t.Fatal(err, approvals)
	}
	l.guard.mode = "always"
	if err := save("이전처럼", "Python으로 바꿔", "이전처럼"); !errors.Is(err, errUnsupportedPreference) || count.Load() != 4 || len(l.Agent.Facts) != 1 {
		t.Fatal("always bypassed verification", err)
	}
	if len(l.Session.Usage) != 1 || l.Session.Usage[0].Calls != 4 || l.Session.Usage[0].Failed != 1 {
		t.Fatal(l.Session.Usage)
	}
}

func TestReviewedPreferenceEvidence(t *testing.T) {
	l := testLoop(t)
	count := preferenceServer(t, l, "always")
	for i, user := range []string{"이 경험을 기억해", "방법을 배워", "한 줄씩 해줘", "한 줄씩 고쳐줘"} {
		l.Client = &script{calls("response_submit", `{"content":"ok"}`)}
		if err := l.Turn(t.Context(), user); err != nil {
			t.Fatal(err)
		}
		text := "Python으로 교정"
		if i >= 2 {
			text = "한 줄씩 교정"
		}
		claim := Claim{Turn: l.Session.TurnID, Kind: "preference", Text: text, Quote: user}
		l.Client = &script{{Content: string(promptJSON([]Claim{claim}))}}
		if err := l.Reflect(t.Context(), "idle"); err != nil {
			t.Fatal(err)
		}
		if i < 2 && (len(l.Agent.Facts) != 0 || len(l.Agent.Learning.Books["general"].Observations) != 0) {
			t.Fatal("unverified preference retained")
		}
		if i < 3 && l.Agent.Profile("general")["preference"] != "" {
			t.Fatal("premature adoption")
		}
	}
	if count.Load() != 4 || l.Agent.Profile("general")["preference"] != "한 줄씩 교정" {
		t.Fatal(l.Agent.Facts)
	}
}

func TestPreferenceWithoutDecisions(t *testing.T) {
	l := testLoop(t)
	for _, mode := range []string{"always", "auto", "ask"} {
		l.guard.mode = mode
		f := Fact{Source: "그거 기억해", Value: "Python", Explicit: true}
		if err := l.verifyPreference(t.Context(), f.Source, f); !errors.Is(err, errUncheckedPreference) {
			t.Fatal(mode, err)
		}
		f.Value = f.Source
		if err := l.verifyPreference(t.Context(), f.Source, f); (err == nil) != (mode == "ask") {
			t.Fatal(mode, err)
		}
	}
}
