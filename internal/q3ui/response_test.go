package q3ui

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestPlainAndSubmittedMessages(t *testing.T) {
	m := call("response_write", `{"content":"hidden draft"}`)
	m.Content = "준비할게요."
	s := fixture(t, replies{m, call("response_submit", `{"content":"최종 답변"}`)})
	id := run(t, s, request{Action: "create", Text: "QA"}).(data)["Agent"].(string)
	sent := run(t, s, request{Action: "send", Agent: id, Text: "요청"}).(status)
	until(t, s, func(st status) bool { return !st.Busy })
	v := run(t, s, request{Action: "view", Agent: id, Session: sent.Session}).(view)
	b, _ := json.Marshal(v)
	if len(v.Messages) != 3 || v.Messages[1].Text != "준비할게요." || v.Messages[1].Submitted || !v.Messages[2].Submitted || v.Messages[2].Text != "최종 답변" || strings.Contains(string(b), "hidden draft") {
		t.Fatal(v.Messages)
	}
	slot := s.agents[id]
	s.progress(slot, "plain", "준비할게요.")
	s.progress(slot, "generate", "")
	s.progress(slot, "submitted", "최종 답변")
	s.progress(slot, "generate", "")
	if len(slot.status.Lines) != 2 || slot.status.Lines[0].Submitted || !slot.status.Lines[1].Submitted || slot.status.Preview != "" {
		t.Fatal(slot.status)
	}
}
