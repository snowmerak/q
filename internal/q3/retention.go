package q3

import (
	"encoding/json"
	"slices"
	"strings"

	llm "github.com/snowmerak/q/v3/pkg/llm"
)

// Keep the exact user wording and successful lifecycle exchanges apart from
// model-generated summaries. Older entries remain in History if space runs out.
func (l *Loop) requestAnchors(end, anchor int) string {
	type entry struct {
		Request   string `json:"request,omitempty"`
		Objective string `json:"task_start,omitempty"`
		Question  string `json:"question,omitempty"`
		Answer    string `json:"answer,omitempty"`
	}
	h := l.Session.History
	room := l.chatWindow() / 10
	var kept []entry
	for i := end - 1; i >= 0 && room > 0; i-- {
		m := h[i]
		var e entry
		switch m.Role {
		case llm.RoleUser:
			if i == anchor-1 || m.Content == "" {
				continue
			}
			e.Request = m.Content
		case llm.RoleTool:
			c, ok := pairedCall(h, i)
			if !ok || (c.Function.Name != "task_start" && c.Function.Name != "ask_to_user") {
				continue
			}
			if c.Function.Name == "ask_to_user" && !l.Session.QuestionAnswered(i) || c.Function.Name == "task_start" && failedResult(m.Content) {
				continue
			}
			var a toolArguments
			if json.Unmarshal([]byte(c.Function.Arguments), &a) != nil {
				continue
			}
			if c.Function.Name == "task_start" {
				e.Objective = a.Objective
			} else {
				e.Question, e.Answer = a.Question, m.Content
			}
		default:
			continue
		}
		size := estimate(e) + 1
		if size > room {
			continue
		}
		room -= size
		kept = append(kept, e)
	}
	if len(kept) == 0 {
		return ""
	}
	slices.Reverse(kept)
	return string(promptJSON(kept))
}

func pairedCall(h []llm.Message, i int) (llm.ToolCall, bool) {
	if i > 0 && i < len(h) && h[i].Role == llm.RoleTool && h[i].ToolCallID != "" {
		j := i - 1
		for j >= 0 && h[j].Role == llm.RoleTool {
			j--
		}
		if j >= 0 && h[j].Role == llm.RoleAssistant {
			for _, c := range h[j].ToolCalls {
				if c.ID == h[i].ToolCallID {
					return c, true
				}
			}
		}
	}
	return llm.ToolCall{}, false
}

// QuestionAnswered is called for the tool result paired with ask_to_user.
// Older sessions have only the result text to distinguish interruptions.
func (s *Session) QuestionAnswered(at int) bool {
	if at < 0 || at >= len(s.History) || s.History[at].Role != llm.RoleTool {
		return false
	}
	_, answered := slices.BinarySearch(s.AnsweredQuestions, at)
	return answered || !failedResult(s.History[at].Content)
}

func failedResult(text string) bool {
	for _, p := range []string{"Error:", "tool failed:", "Not executed", "Interrupted;", "Batch not executed"} {
		if strings.HasPrefix(text, p) {
			return true
		}
	}
	return false
}

type skillPage struct{ ID, Path, Cursor string }

func (l *Loop) skillAt(i int) (skillPage, llm.ToolCall, bool) {
	h := l.Session.History
	c, ok := pairedCall(h, i)
	var page skillPage
	if !ok || (c.Function.Name != "get_skill" && c.Function.Name != "get_skill_resource") ||
		json.Unmarshal([]byte(c.Function.Arguments), &page) != nil || !visibleSkill(l.Agent.Docs[page.ID], Scope(l.Session.Project)) ||
		failedResult(h[i].Content) || h[i].Content == "" || strings.HasSuffix(h[i].Content, " [truncated]") {
		return page, c, false
	}
	if page.Cursor == "" {
		page.Cursor = "0"
	}
	return page, c, true
}

// Select the newest version of each page. Persist only transcript positions,
// never reread a file or acquire new access while rebuilding a prompt.
func (l *Loop) retainSkills(end int) []int {
	var indices []int
	seen := map[skillPage]bool{}
	room := l.chatWindow() / 10
	for i := end - 1; i >= 0; i-- {
		page, call, ok := l.skillAt(i)
		if !ok || seen[page] {
			continue
		}
		seen[page] = true
		cost := estimate(call) + estimate(l.Session.History[i]) + 24
		if cost > room && len(indices) > 0 {
			break
		}
		if cost > l.chatWindow()*85/100 {
			continue
		}
		indices = append(indices, i)
		room -= cost
		if room <= 0 {
			break
		}
	}
	slices.Reverse(indices)
	return indices
}

func (l *Loop) retainedPairs() []llm.Message {
	s := l.Session
	var pairs []llm.Message
	for _, i := range s.RetainedSkills {
		if i >= s.Digest.Through {
			continue
		}
		_, c, ok := l.skillAt(i)
		if !ok {
			continue
		}
		pairs = append(pairs, llm.Message{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{c}}, s.History[i])
	}
	return pairs
}

// Only replace a repeated successful read when its complete identical body
// is present earlier in this exact request. Short replays always use originals.
func (l *Loop) reuseSkills(msgs []llm.Message, from int) {
	s := l.Session
	known := map[skillPage]string{}
	for _, i := range s.RetainedSkills {
		if i < from {
			if page, _, ok := l.skillAt(i); ok {
				known[page] = s.History[i].Content
			}
		}
	}
	for j := 1; j < len(msgs); j++ {
		i := from + j - 1
		page, _, ok := l.skillAt(i)
		if !ok {
			continue
		}
		body := s.History[i].Content
		if known[page] == body {
			msgs[j].Content = "Unchanged skill page already in this context. Use the earlier full result for this ID, path and cursor."
		}
		known[page] = body
	}
}
