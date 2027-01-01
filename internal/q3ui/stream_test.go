package q3ui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/snowmerak/q/v3/internal/q3"
	"github.com/snowmerak/q/v3/pkg/llm/gateway"
)

func TestStreamingStatusAndInterruption(t *testing.T) {
	for _, stop := range []bool{false, true} {
		release := make(chan struct{})
		upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == "GET" {
				_, _ = fmt.Fprint(w, `{"data":[{"id":"test"}]}`)
				return
			}
			var req struct{ Stream bool }
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil || !req.Stream {
				t.Error("missing stream request", err)
			}
			w.Header().Set("Content-Type", "text/event-stream")
			for _, v := range []string{"<thi", "nk>hidden</think>안", "녕"} {
				_, _ = fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q,\"reasoning\":\"private\"}}]}\n\n", v)
			}
			w.(http.Flusher).Flush()
			select {
			case <-r.Context().Done():
				return
			case <-release:
			}
			_, _ = fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"하세요\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
		}))
		t.Cleanup(upstream.Close)
		s := fixture(t, nil)
		s.client = nil
		s.providers = &providers{}
		t.Cleanup(s.providers.close)
		s.cfg.LLM.Providers = []gateway.ProviderConfig{{ID: "test", Type: "openai-compatible", BaseURL: upstream.URL + "/v1", Enabled: true}}
		a := run(t, s, request{Action: "create", Text: "A"}).(data)["Agent"].(string)
		st := run(t, s, request{Action: "send", Agent: a, Text: "hi"}).(status)
		got := until(t, s, func(x status) bool { return x.Preview == "안녕" || !x.Busy })
		if !got.Busy {
			t.Fatal("missing live preview", got)
		}
		r := request{Action: "view", Agent: a, Session: st.Session}
		if len(run(t, s, r).(view).Messages) != 0 {
			t.Fatal("committed draft")
		}
		if stop {
			run(t, s, request{Action: "stop", ID: st.ID, Agent: a})
		} else {
			close(release)
		}
		until(t, s, func(x status) bool { return !x.Busy })
		v := run(t, s, r).(view)
		if v.Status.Preview != "" || v.Pending != stop || stop && len(v.Messages) != 1 || !stop && (len(v.Messages) != 2 || v.Messages[1].Text != "안녕하세요") {
			t.Fatalf("stop=%t: %+v", stop, v)
		}
	}
}

// Optional live check. Never open the user's data directory or send real history.
func TestLiveLearningStream(t *testing.T) {
	url, model := os.Getenv("Q3_TEST_CHAT_URL"), os.Getenv("Q3_TEST_CHAT_MODEL")
	if url == "" || model == "" {
		t.Skip("set Q3_TEST_CHAT_URL and Q3_TEST_CHAT_MODEL")
	}
	s := fixture(t, nil)
	s.ctx = t.Context()
	s.client = nil
	s.providers = &providers{}
	defer s.providers.close()
	s.cfg.LLM.Providers = []gateway.ProviderConfig{{ID: "qa", Type: "openai-compatible", Enabled: true, BaseURL: url}}
	s.cfg.LLM.Roles.ChatModel = "qa/" + model
	a := run(t, s, request{Action: "create", Text: "QA"}).(data)["Agent"].(string)
	var session string
	invoke := func(action, text string) {
		st := run(t, s, request{Action: action, Agent: a, Session: session, Text: text}).(status)
		if st.Session != "" {
			session = st.Session
		}
		previews := 0
		for st.Busy {
			time.Sleep(80 * time.Millisecond)
			st = run(t, s, request{Action: "status"}).(status)
			if st.Prompt != nil {
				run(t, s, request{Action: "answer", Agent: a, ID: st.Prompt.ID, Text: "계속해"})
			}
			if st.Preview != "" {
				previews++
			}
		}
		if st.Error != "" {
			t.Fatal(st.Error)
		}
		t.Log(action, "live snapshots", previews)
	}
	invoke("send", "지난 앱 배포에서 네가 내 의견에 바로 동의하지 않고 차분하게 반례를 보여줘서 데이터 손실을 막았어. 네가 위험을 검토하고 내가 최종 결정을 내린 방식이 좋았어. 짧게 한 문장으로 답해 줘.")
	invoke("send", "오늘은 다른 프로젝트의 DB 이전에서 네가 침착하게 내 가정에 이의를 제기해서 장애를 피했어. 네가 근거를 검토하고 선택은 내게 맡겨줘서 협업이 잘 됐어. 간단히 답해 줘.")
	invoke("learn", "")
	v := run(t, s, request{Action: "view", Agent: a, Session: session}).(view)
	if len(v.Messages) < 4 || v.LastReview != "done" || v.CanLearn {
		t.Fatalf("messages %d review %s", len(v.Messages), v.LastReview)
	}
	for _, m := range v.Messages {
		if strings.Contains(m.Text, "<think>") {
			t.Fatal("exposed reasoning")
		}
	}
	st, err := q3.Load(s.dir)
	if err != nil {
		t.Fatal(err)
	}
	b := st.Agents[0].Learning.Books["general"]
	t.Log("observations", len(b.Observations), "traits", v.Traits)
}
