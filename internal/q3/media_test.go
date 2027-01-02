package q3

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/snowmerak/q/v3/internal/workmedia"
	llm "github.com/snowmerak/q/v3/pkg/llm"
	"github.com/snowmerak/q/v3/pkg/llm/providers/openai"
)

type mediaClient struct {
	chat      []llm.ChatRequest
	summaries []llm.ChatRequest
	reject    []error
	usage     int
}

func (c *mediaClient) Chat(_ context.Context, r llm.ChatRequest) (*llm.ChatResponse, error) {
	m := calls("response_submit", `{"content":"ok"}`)
	if len(r.Tools) == 0 {
		c.summaries = append(c.summaries, r)
		m = llm.Message{Content: `{"previous_work":["checked"]}`}
	} else {
		c.chat = append(c.chat, r)
		if len(c.reject) > 0 {
			e := c.reject[0]
			c.reject = c.reject[1:]
			return nil, e
		}
	}
	return &llm.ChatResponse{Choices: []llm.Choice{{Message: m}}, Usage: llm.Usage{PromptTokens: c.usage}}, nil
}

func sendSample(t *testing.T, l *Loop, input string) error {
	t.Helper()
	files := []workmedia.File{
		{Name: "audio.wav", Data: []byte("RIFF0000WAVEfmt " + strings.Repeat("a", 256<<10))},
		{Name: "movie.mp4", Data: []byte("\x00\x00\x00\x18ftypmp42\x00\x00\x00\x00mp42isom")},
	}
	refs, err := workmedia.PrepareFiles(files, 0)
	if err != nil {
		t.Fatal(err)
	}
	return l.SendMedia(t.Context(), input, files, refs)
}
func TestMediaCompactionAndReplay(t *testing.T) {
	l := testLoop(t)
	l.Model = "test/media"
	s := l.Session
	s.History = []llm.Message{{Role: llm.RoleUser, Content: "old"}, {Role: llm.RoleAssistant, Content: "earlier text"}}
	c := &mediaClient{reject: []error{errors.New("context_length_exceeded")}, usage: 7900}
	l.Client = c
	if err := sendSample(t, l, "new"); err != nil {
		t.Fatal(err)
	}
	if len(c.chat) != 2 || len(c.summaries) != 1 || strings.Contains(string(promptJSON(c.summaries)), "input_audio") || strings.Contains(string(promptJSON(c.summaries)), "q3_media") {
		t.Fatal("bad retry or summary")
	}
	for _, r := range c.chat {
		m := r.Messages[len(r.Messages)-1]
		if m.TextContent() != "new" || len(m.ContentParts) != 3 || m.ContentParts[1]["type"] != "input_audio" || m.ContentParts[2]["type"] != "video_url" {
			t.Fatal("lost media")
		}
	}
	if s.Window.Estimated || s.Calibration.Actual != 7900 || s.Window.Used < 7900 || s.Window.Used > 8100 || s.Calibration.Local > 12000 || s.Digest.Through != 2 {
		t.Fatalf("window %+v calibration %+v", s.Window, s.Calibration)
	}
	raw, err := os.ReadFile(filepath.Join(l.Dir, "agents.json"))
	if err != nil || len(raw) > 100000 || strings.Contains(string(raw), "base64,") {
		t.Fatal("state contains payload", err)
	}
	state, err := Load(l.Dir)
	if err != nil {
		t.Fatal(err)
	}
	l.Agent = state.Lookup(l.Agent.ID)
	l.Session = l.Agent.Sessions[0]
	req, err := l.wireMedia(llm.ChatRequest{Messages: l.replay(len(l.Session.History), false)})
	if err != nil || !strings.Contains(string(promptJSON(req.Messages)), "data:video/mp4;base64,") {
		t.Fatal("lost after reload", err)
	}
}

func TestMediaRejectRestoresEditableInput(t *testing.T) {
	overflow := errors.New("maximum context length")
	for _, test := range []struct {
		errs []error
		want int
	}{
		{[]error{overflow, overflow}, 2},
		{[]error{&openai.APIError{StatusCode: 413, Message: "maximum context length"}}, 1},
	} {
		l := testLoop(t)
		c := &mediaClient{reject: test.errs}
		l.Client = c
		err := sendSample(t, l, "retry later")
		if !errors.Is(err, errMediaSize) || len(c.chat) != test.want || len(c.summaries) != 0 {
			t.Fatalf("%v calls=%d", err, len(c.chat))
		}
		state, err := Load(l.Dir)
		if err != nil {
			t.Fatal(err)
		}
		a := state.Lookup(l.Agent.ID)
		s := a.Sessions[0]
		if s.Pending || len(s.History) != 0 || len(s.Attachments) > 0 || len(a.Docs) > 0 {
			t.Fatal("rejected input persisted")
		}
		entries, err := os.ReadDir(filepath.Join(l.Dir, mediaFolder(a.ID, s.ID)))
		if (err != nil && !os.IsNotExist(err)) || len(entries) != 0 {
			t.Fatal("files retained", err)
		}
	}
}

func TestMediaOnlyAndNoReportedUsage(t *testing.T) {
	l := testLoop(t)
	c := &mediaClient{}
	l.Client = c
	if err := sendSample(t, l, ""); err != nil {
		t.Fatal(err)
	}
	if !l.Session.Window.Estimated || len(c.chat) != 1 || len(c.chat[0].Messages[1].ContentParts) != 2 {
		t.Fatal("media only")
	}
}
