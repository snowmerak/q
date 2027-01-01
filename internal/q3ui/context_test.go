package q3ui

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/snowmerak/q/v3/internal/q3"
	llm "github.com/snowmerak/q/v3/pkg/llm"
)

func TestSessionContextDuringWork(t *testing.T) {
	s := fixture(t, replies{
		call("task_start", `{"objective":"교정"}`),
		call("memory_set_active_work", `{"description":"1장 검토","next_action":"문장 확인"}`),
		call("response_write", `{"content":"hidden draft"}`),
		call("ask_to_user", `{"question":"다음으로 갈까요?"}`),
		call("memory_complete_work", `{"work_id":"w1","result":"교정 완료"}`),
		call("memory_record_fact", `{"fact":"파일 확인","source":"chapter.md"}`),
		call("response_submit", `{"content":"끝"}`),
		call("task_complete", `{"outcome":"succeeded","summary":"hidden internal"}`),
	})
	a := run(t, s, request{Action: "create", Text: "A"}).(data)["Agent"].(string)
	b := run(t, s, request{Action: "create", Text: "B"}).(data)["Agent"].(string)
	sent := run(t, s, request{Action: "send", Agent: a, Text: "시작"}).(status)
	live := until(t, s, func(st status) bool { return st.Prompt != nil })
	if live.ContextVersion < 2 {
		t.Fatal(live)
	}
	req := request{Action: "sessionContext", Agent: a, Session: sent.Session}
	current := run(t, s, req).(*sessionContext)
	if current.Objective != "교정" || len(current.Work.Active) != 1 || current.Work.Active[0].Next != "문장 확인" {
		t.Fatal(current)
	}
	if _, err := s.handle(t.Context(), request{Action: "sessionContext", Agent: b, Session: sent.Session}); err == nil {
		t.Fatal("cross-agent snapshot")
	}
	run(t, s, request{Action: "answer", Agent: a, ID: live.Prompt.ID, Text: "네"})
	until(t, s, func(st status) bool { return !st.Busy })
	done := run(t, s, req).(*sessionContext)
	if current.Work.Active[0].Text != "1장 검토" || done.Objective != "" || len(done.Work.Active) != 0 || len(done.Work.Previous) != 1 || done.Work.Previous[0].Result != "교정 완료" || len(done.Work.Facts) != 1 || done.Work.Facts[0].Source != "chapter.md" {
		t.Fatal("snapshot changed or missing", current, done)
	}
	body, _ := json.Marshal([]*sessionContext{current, done})
	if strings.Contains(string(body), "hidden") {
		t.Fatal("exposed private content")
	}
}

func TestSessionContextSummary(t *testing.T) {
	s := fixture(t, nil)
	a, err := s.state.Create("A")
	if err != nil {
		t.Fatal(err)
	}
	sess, err := a.Session("", "")
	if err != nil {
		t.Fatal(err)
	}
	sess.History = []llm.Message{{Role: llm.RoleUser, Content: "secret request"}, {Role: llm.RoleAssistant, Content: "private output"}, {Role: llm.RoleUser, Content: "current"}}
	sess.Digest = q3.Digest{Through: 2, Text: `{"current_request":["검토"],"facts":"기록","private":"hidden"}`, Requests: "raw history"}
	req := request{Action: "sessionContext", Agent: a.ID, Session: sess.ID}
	snapshot := run(t, s, req).(*sessionContext)
	body, _ := json.Marshal(snapshot)
	if snapshot.Compacted != 2 || strings.Join(snapshot.Summary["facts"], "") != "기록" || snapshot.SummaryText != "" || len(snapshot.Summary) != 2 || strings.Contains(string(body), "raw history") || strings.Contains(string(body), "secret request") {
		t.Fatal(snapshot)
	}
	sess.Digest.Text = "일반 텍스트 요약"
	if got := run(t, s, req).(*sessionContext); got.SummaryText != sess.Digest.Text || got.Summary != nil {
		t.Fatal(got)
	}
}
