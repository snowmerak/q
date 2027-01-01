package q3

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	llm "github.com/snowmerak/q/v3/pkg/llm"
	"github.com/snowmerak/q/v3/pkg/task"
)

// Draft bodies live only on the pending session. The durable transcript
// contains receipts, never the content arguments or intermediate readouts.
type responseDraft struct {
	Text     string
	Revision int
}

type draftReceipt struct {
	Revision int `json:"revision"`
	Lines    int `json:"lines"`
	Start    int `json:"start_line,omitempty"`
	End      int `json:"end_line,omitempty"`
}

func responseTools() []llm.Tool {
	write := tool("response_write", "Create or replace this turn's private draft. Only response_submit publishes it.", "content")
	appendText := tool("response_append", "Append exact text to the draft. Include any needed leading newline.", "content")
	read := tool("response_read", "Read current draft lines with LINE#HASH anchors. Optional inclusive 1-based range.")
	edit := tool("response_edit", "Replace draft lines using current response_read anchors. end_anchor defaults to start_anchor.", "start_anchor", "new_content")
	submit := tool("response_submit", "Call alone. Submit the draft with {}, or supply content for a direct final answer instead. If a task is open, close it with task_complete next.")
	for _, key := range []string{"start_line", "end_line"} {
		read.Function.Parameters["properties"].(object)[key] = object{"type": "integer", "minimum": 1}
	}
	edit.Function.Parameters["properties"].(object)["end_anchor"] = object{"type": "string"}
	submit.Function.Parameters["properties"].(object)["content"] = object{"type": "string"}
	return []llm.Tool{write, appendText, read, edit, submit}
}

func isResponseTool(name string) bool {
	switch name {
	case "response_write", "response_append", "response_read", "response_edit", "response_submit":
		return true
	}
	return false
}

// Keep the original calls in the executor only. Native provider output may
// contain another copy of the arguments even when the visible call is scrubbed.
func responseTranscript(m llm.Message) llm.Message {
	if !slices.ContainsFunc(m.ToolCalls, func(c llm.ToolCall) bool { return isResponseTool(c.Function.Name) }) {
		return m
	}
	m.ResponseOutput = nil
	m.ResponseModel = ""
	m.ToolCalls = slices.Clone(m.ToolCalls)
	for i, c := range m.ToolCalls {
		if isResponseTool(c.Function.Name) {
			m.ToolCalls[i].Function.Arguments = "{}"
		}
	}
	return m
}

func (s *Session) respond(name string, a toolArguments, alone bool) (string, error) {
	d := s.Draft
	if name == "response_submit" {
		if !alone {
			return "", errors.New("call response_submit alone after drafting and before task_complete")
		}
		text := a.Content
		if text == "" && d != nil {
			text = d.Text
		}
		if strings.TrimSpace(text) == "" {
			return "", errors.New("response_submit requires nonempty content or a draft from response_write")
		}
		s.Submitted = true
		s.Draft = nil
		return text, nil
	}
	if d == nil && name != "response_write" {
		return "", errors.New("start a draft with response_write first, or submit content directly")
	}
	var text string
	normalize := func(v string) string { return strings.ReplaceAll(v, "\r\n", "\n") }
	switch name {
	case "response_write":
		text = normalize(a.Content)
		if strings.TrimSpace(text) == "" {
			return "", errors.New("response_write requires nonempty content")
		}
	case "response_append":
		if a.Content == "" {
			return "", errors.New("response_append requires content")
		}
		text = d.Text + normalize(a.Content)
	case "response_read":
		n := strings.Count(d.Text, "\n") + 1
		first, last := max(1, a.StartLine), a.EndLine
		if last == 0 {
			last = n
		}
		if first > n || last > n {
			return "", fmt.Errorf("draft has %d lines. Use response_read within that range", n)
		}
		return string(promptJSON(draftReceipt{Revision: d.Revision, Lines: n, Start: first, End: last})), nil
	case "response_edit":
		lines := strings.Split(d.Text, "\n")
		first, last, err := task.DraftRange(lines, a.StartAnchor, a.EndAnchor)
		if err != nil {
			return "", err
		}
		text = strings.Join(slices.Replace(lines, first-1, last, strings.Split(normalize(a.NewContent), "\n")...), "\n")
	default:
		return "", errors.New("unknown response operation")
	}
	if d == nil {
		d = &responseDraft{}
		s.Draft = d
	}
	d.Text = text
	d.Revision++
	return string(promptJSON(draftReceipt{Revision: d.Revision, Lines: strings.Count(text, "\n") + 1})), nil
}

// Reconstruct requested ranges only in the model input. A subsequent edit
// invalidates old reads. No draft text enters summaries, archives or reviews.
func (s *Session) renderDraftReads(msgs []llm.Message, from int) {
	if s.Draft == nil {
		return
	}
	var lines []string
	for j := 1; j < len(msgs); j++ {
		i := from + j - 1
		c, ok := pairedCall(s.History, i)
		if !ok || c.Function.Name != "response_read" {
			continue
		}
		var r draftReceipt
		if json.Unmarshal([]byte(s.History[i].Content), &r) != nil || r.Revision != s.Draft.Revision || r.Start < 1 || r.End < r.Start {
			continue
		}
		if lines == nil {
			lines = strings.Split(s.Draft.Text, "\n")
		}
		if r.End <= len(lines) {
			msgs[j].Content += "\n" + task.FormatLineAnchors(lines[r.Start-1:r.End], r.Start)
		}
	}
}

const submittedReceipt = "response submitted"

func (s *Session) IsSubmittedAnswer(at int) bool {
	if at < 2 || at >= len(s.History) || s.History[at].Role != llm.RoleAssistant || s.History[at-1].Content != submittedReceipt {
		return false
	}
	c, ok := pairedCall(s.History, at-1)
	return ok && c.Function.Name == "response_submit"
}
