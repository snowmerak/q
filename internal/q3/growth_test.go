package q3

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	llm "github.com/snowmerak/q/v3/pkg/llm"
)

func TestSummaryTargetIsSoft(t *testing.T) {
	for _, mode := range []string{"manual", "automatic"} {
		t.Run(mode, func(t *testing.T) {
			l := testLoop(t)
			l.ChatWindow = 32768
			s := l.Session
			s.History = []llm.Message{
				{Role: llm.RoleUser, Content: "earlier"},
				{Role: llm.RoleAssistant, Content: strings.Repeat("가", 30000)},
				{Role: llm.RoleUser, Content: "keep current"},
			}
			memo := strings.Repeat("나", 3600) + "마지막 조건"
			c := &memoryTestClient{latency: 29 * time.Minute, reply: memo}
			l.Client = c
			synctest.Test(t, func(t *testing.T) {
				if mode == "manual" {
					if err := l.Compact(t.Context()); err != nil {
						t.Fatal(err)
					}
				} else if _, err := l.request(t.Context()); err != nil {
					t.Fatal(err)
				}
			})
			if s.Digest.Text != memo || c.req.MaxTokens == nil || *c.req.MaxTokens <= 3600 || !strings.Contains(c.req.Messages[0].Content, "3276 tokens") {
				t.Fatal("summary target incorrectly constrained generation or storage")
			}
			req, err := l.request(t.Context())
			if err != nil || !strings.Contains(req.Messages[0].Content, memo) {
				t.Fatalf("memo clipped during replay: %v", err)
			}
			c.latency = 0
			s.History = append(s.History, llm.Message{Role: llm.RoleUser, Content: "latest"})
			if err := l.Compact(t.Context()); err != nil || !strings.Contains(c.req.Messages[1].Content, memo) {
				t.Fatalf("previous memo clipped on next compaction: %v", err)
			}
			l.ChatWindow = 4096
			req, err = l.request(t.Context())
			if err != nil || s.Digest.Text != memo || req.Messages[len(req.Messages)-1].Content != "latest" || estimate(req.Messages)+estimate(req.Tools) > l.ChatWindow*85/100 {
				t.Fatalf("smaller model lost current turn or changed saved memo: %v", err)
			}
		})
	}
}

func TestDigestAndLongTask(t *testing.T) {
	l := testLoop(t)
	s := l.Session
	l.ChatWindow = 4096
	l.Model = "chat"
	for range 8 {
		s.History = append(s.History, llm.Message{Role: llm.RoleUser, Content: strings.Repeat("이전 요청", 110)}, llm.Message{Role: llm.RoleAssistant, Content: "old reply"})
	}
	s.History = append(s.History, llm.Message{Role: llm.RoleUser, Content: "keep current"})
	s.Pending = true
	s.Objective = "test deployment"
	before, _ := json.Marshal(s.History)
	l.Client = &script{{Content: "이전 대화 요약"}}
	req, err := l.request(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	through := s.Digest.Through
	if through == 0 || s.History[through].Role != llm.RoleUser || !strings.Contains(req.Messages[0].Content, "이전 대화 요약") || req.Messages[len(req.Messages)-1].Content != "keep current" {
		t.Fatal(s.Digest)
	}
	st, err := Load(l.Dir)
	if err != nil {
		t.Fatal(err)
	}
	restored := st.Agents[0].Sessions[0]
	after, _ := json.Marshal(restored.History)
	if string(before) != string(after) || restored.Digest != s.Digest || !restored.Pending || restored.Objective != s.Objective || len(st.Agents[0].Learning.Queue) > 0 {
		t.Fatal("digest changed authoritative state")
	}
	call := calls("read_file", "{}")
	call.Role = llm.RoleAssistant
	s.History = append(s.History, call, llm.Message{Role: llm.RoleTool, ToolCallID: "c", Content: strings.Repeat("원본 출력", 3000)})
	req, err = l.request(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	n := len(req.Messages)
	if n < 4 || len(req.Messages[n-2].ToolCalls) != 1 || req.Messages[n-1].ToolCallID != "c" || !strings.Contains(req.Messages[0].Content, s.Objective) || estimate(req.Messages)+estimate(req.Tools) > l.ChatWindow*85/100 || len(s.History[len(s.History)-1].Content) < 30000 {
		t.Fatal("truncated a stored result or detached tool group", n)
	}
	s.History = append(s.History, llm.Message{Role: llm.RoleUser, Content: strings.Repeat("가", 5000)})
	if _, err = l.request(t.Context()); err == nil {
		t.Fatal("silently shortened current user input")
	}
}

func TestScopedCharacterEvidence(t *testing.T) {
	l := testLoop(t)
	l.Session.Project = "test"
	scope := Scope("test")
	for i, quote := range []string{"먼저 반례를 살펴서 문제가 줄었어", "다른 작업에서도 미리 오류를 찾아서 좋았어"} {
		l.Client = &script{{Content: "ok"}}
		if err := l.Turn(t.Context(), quote); err != nil {
			t.Fatal(err)
		}
		claims := []Claim{}
		for _, kind := range []string{"persona", "relationship", "value"} {
			claims = append(claims, Claim{Kind: kind, Turn: l.Session.TurnID, Text: "관찰", Quote: quote})
		}
		data, _ := json.Marshal(claims)
		replies := script{{Content: string(data)}}
		if i == 1 {
			replies = append(replies, llm.Message{Content: `[{"kind":"persona","id":null,"text":"혼합 오류","evidence":[0,3]}]`}, llm.Message{Content: `[{"kind":"persona","id":null,"text":"신중한 검토자","evidence":[0,5]},{"kind":"relationship","id":null,"text":"함께 반례 검토","evidence":[1,4]},{"kind":"value","id":null,"text":"미리 검증","evidence":[2,3]}]`})
		}
		l.Client = &replies
		if err := l.Reflect(t.Context(), "idle"); err != nil {
			t.Fatal(err)
		}
		if i == 0 && len(l.Agent.Character(scope)) != 0 {
			t.Fatal("premature learning")
		}
	}
	st, err := Load(l.Dir)
	if err != nil {
		t.Fatal(err)
	}
	a := st.Agents[0]
	traits := a.Character(scope)
	if len(traits) != 3 || !traits[0].Project || len(traits[0].Evidence) != 2 || len(a.Character("general")) != 0 || len(a.CurrentValues(scope)) != 1 || !strings.Contains(l.system().Content, "신중한 검토자") {
		t.Fatal(traits)
	}
	if _, err = a.Remember(l.Session, "우리 관계는 동료", "relationship", "동료", "우리 관계는 동료", true); err != nil {
		t.Fatal(err)
	}
	if len(a.Character(scope)) != 2 || a.Profile(scope)["relationship"] != "동료" {
		t.Fatal("correction ignored")
	}
}

type testChatStream struct {
	script
	pieces []llm.Choice
	closed bool
}

func (c *testChatStream) ChatStream(context.Context, llm.ChatRequest) (llm.Stream, error) {
	return c, nil
}
func (c *testChatStream) Recv() (*llm.ChatChunk, error) {
	if len(c.pieces) == 0 {
		return nil, io.EOF
	}
	choice := c.pieces[0]
	c.pieces = c.pieces[1:]
	return &llm.ChatChunk{Choices: []llm.Choice{choice}}, nil
}
func (c *testChatStream) Close() error { c.closed = true; return nil }

func TestStreamToolBoundary(t *testing.T) {
	l := testLoop(t)
	l.Session.Objective = "finish"
	c := &testChatStream{pieces: []llm.Choice{
		{Phase: "commentary", Delta: &llm.Message{Content: "commentary"}},
		{Message: calls("task_com", `{"summary":"private",`)},
		{Message: calls("plete", `"outcome":"succeeded","reply":"완료"}`), FinishReason: "tool_calls"},
	}}
	l.Client = c
	var preview []string
	l.Progress = func(phase, value string) {
		if phase == "preview" {
			preview = append(preview, value)
		}
	}
	if err := l.Turn(t.Context(), "continue"); err != nil {
		t.Fatal(err)
	}
	if !c.closed || l.Session.Pending || strings.Join(preview, "") != "완료" {
		t.Fatal(c.closed, preview)
	}
	c.pieces = []llm.Choice{{Delta: &llm.Message{Content: "partial"}}}
	if err := l.Turn(t.Context(), "next"); !errors.Is(err, io.ErrUnexpectedEOF) || !l.Session.Pending || l.Session.History[len(l.Session.History)-1].Role != llm.RoleUser {
		t.Fatal(err)
	}
}
