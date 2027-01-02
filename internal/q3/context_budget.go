package q3

import (
	"context"
	"errors"
	"fmt"
	"strings"

	llm "github.com/snowmerak/q/v3/pkg/llm"
)

type promptCalibration struct {
	Model, Tools           string
	Local, Actual, Through int
}

type inputPlan struct {
	count, end, anchor, before int
}

// Reserve space before appending an incoming result. Do not compact (or
// persist a new boundary) until every result in its batch is safely recorded.
// An interrupted turn can always recompute the plan from the transcript.
func (l *Loop) reserveInput(m llm.Message) {
	s := l.Session
	l.reserved = nil
	if l.ACP || s.Window.Limit != l.chatWindow() || s.Window.Model != l.Model ||
		(m.Role != llm.RoleUser && m.Role != llm.RoleTool) {
		return
	}
	h := s.History
	before := s.Window.Used + estimate(m)
	if len(h) > 0 && h[len(h)-1].Role == llm.RoleAssistant {
		before += estimate(h[len(h)-1])
	}
	if before <= l.chatWindow()*85/100 {
		return
	}
	projected := *s
	projected.History = append(h[:len(h):len(h)], m)
	if !completeGroups(projected.History[s.Digest.Through:]) {
		return
	}
	view := *l
	view.Session = &projected
	end, anchor, _ := view.cut(false)
	if end > s.Digest.Through {
		l.reserved = &inputPlan{count: len(h) + 1, end: end, anchor: anchor, before: before}
	}
}

// A measured prompt already includes the provider's tool formatting. Add only
// the locally estimated growth since that request, within the same projection.
func (l *Loop) predicted(local int, tools []llm.Tool) int {
	c := l.Session.Calibration
	if c.Actual > 0 && c.Local > 0 && local >= c.Local && c.Model == l.Model && c.Through == l.Session.Digest.Through && c.Tools == toolDigest(tools) && !l.ACP {
		return c.Actual + (local - c.Local)
	}
	return local
}

func (l *Loop) observePrompt(req llm.ChatRequest, actual int) {
	if l.ACP || actual <= 0 || l.Session == nil {
		return
	}
	s := l.Session
	s.Calibration = promptCalibration{}
	if !l.shortReplay && !strings.HasPrefix(req.Model, "group:") {
		s.Calibration = promptCalibration{Model: req.Model, Tools: toolDigest(req.Tools), Local: estimate(req.Messages) + estimate(req.Tools) + 64, Actual: actual, Through: s.Digest.Through}
	}
	s.Window = Window{Model: req.Model, Used: actual, Limit: l.chatWindow()}
	l.reportWindow(s.Window)
}

var errContextLimit = errors.New("model input exceeds the context window")

func inputStatus(err error) int {
	var status interface{ HTTPStatusCode() int }
	if errors.As(err, &status) {
		return status.HTTPStatusCode()
	}
	// Some adapters return a formatted HTTP error without a typed status.
	switch {
	case strings.Contains(err.Error(), "HTTP 413"):
		return 413
	case strings.Contains(err.Error(), "HTTP 415"):
		return 415
	}
	return 0
}

// Only map a rejected input, never output truncation or a partial stream.
func inputError(err error) error {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	if code := inputStatus(err); code == 413 || code == 415 {
		return err
	}
	var coded interface{ APIErrorCode() any }
	if errors.As(err, &coded) {
		switch fmt.Sprint(coded.APIErrorCode()) {
		case "context_length_exceeded", "context_limit", "input_too_long":
			return fmt.Errorf("%w: %w", errContextLimit, err)
		}
	}
	lower := strings.ToLower(err.Error())
	for _, phrase := range []string{"context_length_exceeded", "maximum context length", "exceeds the context window", "context length exceeded", "exceeds the available context size", "trying to keep the first", "exceeds the context length", "prompt is too long", "prompt too long", "input exceeds the available context", "exceeds the loaded context length", "exceeds the maximum number of tokens allowed", "input token count exceeds", "exceeds the maximum input token limit", "context window exceeded"} {
		if strings.Contains(lower, phrase) {
			return fmt.Errorf("%w: %w", errContextLimit, err)
		}
	}
	return err
}

// Rebuild only the rejected model request. Never replay an executor or an ACP
// turn. A rejected prefix must not be sent to the summarizer again.
func (l *Loop) recoverContext(ctx context.Context, req llm.ChatRequest) (llm.ChatRequest, error) {
	s := l.Session
	if l.ACP || s.Executing != "" || !completeGroups(req.Messages) {
		return req, errContextLimit
	}
	before := estimate(req.Messages) + estimate(req.Tools) + 64
	end, anchor, cover := l.cut(true)
	compacted := end > s.Digest.Through
	if compacted {
		if err := l.applyCheckpoint(ctx, end, anchor, cover, false, before, true); err != nil {
			return req, err
		}
		msgs := l.replay(len(s.History), false)
		size := estimate(msgs) + estimate(req.Tools) + 64
		if (size < before || hasMedia(req.Messages)) && size <= l.chatWindow()*85/100 {
			req.Messages = msgs
			return req, nil
		}
	}
	budget := l.chatWindow()*85/100 - estimate(req.Tools) - 64
	if !hasMedia(req.Messages) {
		budget = min(estimate(req.Messages)*3/4, budget)
	}
	if budget <= 0 {
		return req, errContextLimit
	}
	return l.shortRequest(req, budget, compacted)
}
