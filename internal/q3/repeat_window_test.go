package q3

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/snowmerak/q/v3/pkg/app/config"
	llm "github.com/snowmerak/q/v3/pkg/llm"
	"github.com/snowmerak/q/v3/pkg/llm/decisions"
)

func TestRepeatVariableWindows(t *testing.T) {
	for _, n := range []int{1, 2, 5, 10, 16, 17} {
		var h []llm.Message
		for pass := 1; pass <= 3; pass++ {
			for i := range n {
				h = appendPair(h, "read_file", fmt.Sprintf(`{"path":"file-%d"}`, i), "same")
			}
			_, r := scanRepeat(h, nil)
			want := 0
			if pass == 3 && n <= 16 {
				want = n
			}
			if r.width != want {
				t.Fatalf("%d x %d got %+v", n, pass, r)
			}
		}
	}
	var h []llm.Message
	for i := range 3 {
		h = appendPair(h, "read_file", `{"path":"a"}`, "A")
		h = appendPair(h, "edit_file", `{"path":"a"}`, "tool failed: stale anchor")
		if i == 1 {
			h = appendPair(h, "search_files", `{"pattern":"check"}`, "no match")
		}
		h = appendPair(h, "read_file", `{"path":"b"}`, "B")
	}
	_, r := scanRepeat(h, nil)
	if r.width != 3 || r.similarity != 75 {
		t.Fatal(r)
	}
}

func TestRepeatProgress(t *testing.T) {
	for _, tc := range []struct {
		name string
		want bool
		add  func([]llm.Message, int) []llm.Message
	}{
		{"reworded searches", true, func(h []llm.Message, i int) []llm.Message {
			return appendPair(h, "search_skills", fmt.Sprintf(`{"query":"저장 방식 키 %d"}`, i), "no match")
		}},
		{"different search scope", false, func(h []llm.Message, i int) []llm.Message {
			return appendPair(h, "search_files", fmt.Sprintf(`{"path":"dir%d","pattern":"error"}`, i), "no match")
		}},
		{"novel search results", false, func(h []llm.Message, i int) []llm.Message {
			return appendPair(h, "search_files", "{}", fmt.Sprintf("result %d", i))
		}},
		{"decreasing failure count", false, func(h []llm.Message, i int) []llm.Message {
			return appendPair(h, "wait", `{"command_id":"job"}`, fmt.Sprintf(`{"done":true,"exit_code":1,"output":"suite run build test name phase final assertions %d failed"}`, 12-i*5))
		}},
		{"successful changes", false, func(h []llm.Message, i int) []llm.Message {
			return appendPair(h, "edit_file", fmt.Sprintf(`{"path":"a","new_content":"%d"}`, i), "ok")
		}},
		{"work completed", false, func(h []llm.Message, i int) []llm.Message {
			return appendPair(h, "memory_complete_work", "{}", "done")
		}},
		{"new error cause", false, func(h []llm.Message, i int) []llm.Message {
			return appendPair(h, "edit_file", `{"path":"a"}`, fmt.Sprintf("tool failed: error number %d", i))
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var h []llm.Message
			for i := range 3 {
				h = appendPair(h, "list_directory", "{}", "same")
				h = appendPair(h, "read_file", `{"path":"a"}`, "same")
				h = appendPair(h, "read_file", `{"path":"b"}`, "same")
				h = tc.add(h, i)
			}
			if got := repeatDue(h, nil); got != tc.want {
				t.Fatal("detected", got)
			}
		})
	}
}

func TestRepeatStrategyAfterDetour(t *testing.T) {
	t.Setenv("Q3_DECISIONS", "")
	var count atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		body := string(b)
		count.Add(1)
		if !strings.Contains(body, "change_strategy") || !strings.Contains(body, "custom") || strings.Contains(body, "private") {
			t.Error(body)
		}
		fmt.Fprint(w, `{"model":"custom","usage":{"input_tokens":12,"output_tokens":3},"answers":[{"name":"change_strategy","type":"predicate","probability":0.92}]}`)
	}))
	defer srv.Close()
	cfg := config.Default()
	cfg.Q3 = &config.Q3Config{ToolApproval: "always"}
	cfg.Decisions = decisions.Config{Providers: []decisions.ProviderConfig{{ID: "test", Protocol: "openai", BaseURL: srv.URL + "/v1"}}, DefaultModelID: "test/default"}
	l := testLoop(t)
	l.Agent.Models.Decisions = "test/custom"
	l.ConfigureModels(cfg, "")
	ctx := l.Meter(t.Context())
	s := l.Session
	s.History = []llm.Message{{Role: llm.RoleUser, Content: "private request"}}
	check := func(text string, want int32) {
		t.Helper()
		for range 3 {
			s.History = appendPair(s.History, "edit_file", `{"path":"private"}`, "tool failed: stale anchor (current private)")
			l.checkpointPrompt(ctx)
		}
		l.checkpointPrompt(ctx)
		out := l.replay(len(s.History), false)
		last := out[len(out)-1].Content
		if !strings.Contains(last, text) || !strings.Contains(last, "stale anchor") || strings.Contains(last, "private") || count.Load() != want {
			t.Fatal(last, count.Load())
		}
	}
	check("100% similarity", 0)
	s.History = appendPair(s.History, "search_files", "{}", "detour")
	check("strategy check recommends", 1)
	if len(s.Usage) != 1 || s.Usage[0].Calls != 1 || s.Usage[0].Model != "test/custom" {
		t.Fatal(s.Usage)
	}
	saved := promptJSON(s.Prompt)
	s.Prompt = nil
	if err := json.Unmarshal(saved, &s.Prompt); err != nil {
		t.Fatal(err)
	}
	check("Replan", 1)
	s.History = appendPair(s.History, "ask_to_user", "{}", "new information")
	check("100% similarity", 1)
	if s.Prompt.Repeats[len(s.Prompt.Repeats)-1].Returns != 0 {
		t.Fatal("crossed clarification")
	}
}

func TestRepeatAdviceFallback(t *testing.T) {
	for _, tc := range []struct {
		status      int
		probability float64
		want        string
	}{
		{200, 0.1, "Check whether the last result"},
		{200, 0.5, "Stop repeating"},
		{503, 0, "Stop repeating"},
	} {
		t.Run(fmt.Sprint(tc.status, tc.probability), func(t *testing.T) {
			t.Setenv("Q3_DECISIONS", "")
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				fmt.Fprintf(w, `{"model":"default","usage":{"input_tokens":12,"output_tokens":3},"answers":[{"name":"change_strategy","type":"predicate","probability":%v}]}`, tc.probability)
			}))
			defer server.Close()
			cfg := config.Default()
			cfg.Decisions = decisions.Config{Providers: []decisions.ProviderConfig{{ID: "test", Protocol: "openai", BaseURL: server.URL + "/v1"}}, DefaultModelID: "test/default"}
			l := testLoop(t)
			l.ConfigureModels(cfg, "")
			s := l.Session
			for i := range 6 {
				s.History = appendPair(s.History, "remember", fmt.Sprintf(`{"key":"bad%d"}`, i), "Error: unknown memory key")
				l.checkpointPrompt(l.Meter(t.Context()))
			}
			msgs := l.replay(len(s.History), false)
			got := msgs[len(msgs)-1].Content
			if !strings.Contains(got, "Stop guessing keys") || !strings.Contains(got, tc.want) || len(s.Usage) != 1 || s.Usage[0].Calls != 1 {
				t.Fatal(got, s.Usage)
			}
		})
	}
}

func TestRepeatHistoryLimitAndACP(t *testing.T) {
	l := testLoop(t)
	for range 70 {
		l.Session.History = appendPair(l.Session.History, "read_file", "{}", "data")
	}
	if samples := recentTools(l.Session.History); len(samples) != 64 {
		t.Fatal(len(samples))
	}
	l.ACP = true
	l.checkpointPrompt(t.Context())
	if l.Session.Prompt != nil {
		t.Fatal("ACP got host instructions")
	}
}
