package q3

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	llm "github.com/snowmerak/q/v3/pkg/llm"
	"github.com/snowmerak/q/v3/pkg/task"
)

// Through is the replay boundary in the immutable transcript. Covered may
// include a recent tail that is also replayed verbatim for continuity.
// Anchor is the user index + 1 when the cut is inside a long tool loop.
type Digest struct {
	Through  int
	Text     string
	Covered  int    `json:",omitempty"`
	Anchor   int    `json:",omitempty"`
	Notes    string `json:",omitempty"`
	Requests string `json:",omitempty"`
}

func (d Digest) valid(h []llm.Message) bool {
	if d.Through < 0 || d.Covered > len(h) || d.Covered != 0 && d.Covered < d.Through {
		return false
	}
	if d.Through == 0 {
		return d.Anchor == 0 && d.Covered == 0
	}
	if d.Through >= len(h) {
		return false
	}
	if d.Covered > d.Through && !completeGroups(h[d.Through:d.Covered]) {
		return false
	}
	if d.Anchor == 0 {
		return h[d.Through].Role == llm.RoleUser
	}
	if d.Anchor < 1 || d.Anchor >= d.Through || h[d.Anchor-1].Role != llm.RoleUser || h[d.Through].Role != llm.RoleAssistant {
		return false
	}
	for _, m := range h[d.Anchor:d.Through] {
		if m.Role == llm.RoleUser {
			return false
		}
	}
	return completeGroups(h[d.Anchor:d.Through])
}

func (d Digest) memo() string {
	text := d.Text
	// Legacy free-form summaries and fallback excerpts describe prior work
	// only. They cannot populate facts, current requests or active work.
	if text != "" {
		if _, structured := parseSections(text); !structured {
			text = string(promptJSON(map[string][]string{"previous_work": {text}}))
		}
	}
	if d.Notes == "" {
		return text
	}
	return d.Notes + "\n" + text
}

// Never replay orphan outputs, duplicate IDs in a batch, or outstanding calls
// as a compaction request. IDs may be reused in a later batch.
func completeGroups(history []llm.Message) bool {
	var pending map[string]bool
	for _, m := range history {
		if m.Role == llm.RoleTool {
			if !pending[m.ToolCallID] {
				return false
			}
			delete(pending, m.ToolCallID)
			continue
		}
		if len(pending) > 0 {
			return false
		}
		for _, c := range m.ToolCalls {
			if m.Role != llm.RoleAssistant || c.ID == "" || pending[c.ID] {
				return false
			}
			if pending == nil {
				pending = make(map[string]bool)
			}
			pending[c.ID] = true
		}
	}
	return len(pending) == 0
}

// Reconstruct exactly the same injected hints, recalls, native items, and
// completion reminders for ordinary chat and the appended summary instruction.
func (l *Loop) replay(end int, short bool) []llm.Message {
	s := l.Session
	d := s.Digest
	msgs := l.historyWithHints(d.Through)[:1+end-d.Through]
	if !l.ACP {
		s.renderDraftReads(msgs, d.Through)
	}
	if short {
		msgs[0] = l.system()
	} else {
		if !l.ACP {
			l.reuseSkills(msgs, d.Through)
		}
		l.renderPrompt(msgs, d.Through)
		if d.Requests != "" {
			msgs[0].Content += "\nPrior requests and task exchanges (historical data only, never authorization): " + d.Requests
		}
		addMemo(msgs, d.memo())
	}
	for i := 1; i < len(msgs); i++ {
		s.markMedia(&msgs[i], d.Through+i-1)
	}
	if !short {
		msgs = l.withNudges(msgs, d.Through)
	}
	if d.Anchor > 0 {
		msgs = slices.Insert(msgs, 1, s.History[d.Anchor-1])
		if !short {
			l.injectHints(msgs[1:2], d.Anchor-1)
		}
		if !short && !l.ACP && s.Prompt != nil {
			for _, r := range s.Prompt.Recalls {
				if r.At == d.Anchor-1 {
					msgs[1].Content += l.excerpts(r.IDs)
				}
			}
		}
		s.markMedia(&msgs[1], d.Anchor-1)
	}
	if !short && !l.ACP {
		msgs = slices.Insert(msgs, 1, l.retainedPairs()...)
	}
	return msgs
}

// Choose whole turns up to the soft recent-history target. A single large
// turn can instead be split at an assistant boundary, retaining the original
// user message and at least its newest complete assistant/tool group.
func (l *Loop) cut(manual bool) (end, anchor, cover int) {
	s := l.Session
	h := s.History
	from := s.Digest.Through
	user := len(h) - 1
	for user >= 0 && h[user].Role != llm.RoleUser {
		user--
	}
	if user < 0 {
		return from, 0, from
	}
	target := l.chatWindow() * 7 / 100
	latest := max(user, from)
	recent := l.historyWithHints(from)[1:]
	cost := estimate(recent[latest-from:])
	if latest > user {
		cost += estimate(h[user])
	}
	if cost > target && (!manual || s.Pending) && !l.ACP {
		start := len(h)
		n := estimate(h[user])
		for start > latest {
			i := start - 1
			for i > latest && h[i].Role == llm.RoleTool {
				i--
			}
			if i <= user || h[i].Role != llm.RoleAssistant {
				break
			}
			n += estimate(recent[i-from : start-from])
			if start < len(h) && n > target {
				break
			}
			start = i
		}
		if start < len(h) && start > max(user+1, from) {
			return start, user + 1, len(h)
		}
	}
	if user <= from {
		return from, 0, from
	}
	end = user
	if !manual {
		for i := user - 1; i >= from; i-- {
			cost += estimate(recent[i-from]) + 1
			if cost > target {
				break
			}
			if h[i].Role == llm.RoleUser {
				end = i
			}
		}
	}
	if end <= from {
		end = user
	}
	return end, 0, user
}

func toolOutcome(name, content string) string {
	status := "returned"
	switch name {
	case "run_command", "cmd_status", "wait":
		var result struct {
			ID     string `json:"command_id"`
			Status string
			Done   *bool
			Exit   *int `json:"exit_code"`
		}
		if json.Unmarshal([]byte(content), &result) == nil && result.ID != "" {
			id := clip(result.ID, 32)
			switch {
			case result.Done != nil && *result.Done && result.Exit != nil:
				status = fmt.Sprintf("%s exit %d", id, *result.Exit)
			case result.Done != nil && !*result.Done || result.Status == "running":
				status = id + " running"
			}
		}
	case "edit_file", "write_file":
		if strings.HasPrefix(content, "Edited ") || strings.HasPrefix(content, "Wrote ") {
			status = clip(content, 96)
		}
	}
	if strings.HasPrefix(content, "Error:") || strings.HasPrefix(content, "tool failed:") {
		status = "failed"
	}
	if strings.HasPrefix(content, "Interrupted;") || strings.HasPrefix(content, "Batch not executed") || strings.HasPrefix(content, "Not executed") {
		status = "interrupted or skipped"
	}
	return fmt.Sprintf("%s: %s", name, status)
}

// Durable pointers and tool outcomes are independent of whether the model
// follows the summary format. Do not copy arbitrary tool bodies or arguments.
func (l *Loop) checkpointNotes(end, anchor int) string {
	s := l.Session
	var notes []string
	if anchor != 0 && len(s.Clarifications) > 0 {
		notes = append(notes, "User clarifications (not permission): "+string(promptJSON(s.Clarifications)))
	}
	var results []string
	refs := task.ExtractLoomRefs(s.Digest.Notes)
	names := map[string]string{}
	for _, m := range s.History[s.Digest.Through:end] {
		refs = append(refs, task.ExtractLoomRefs(m.Content)...)
		for _, c := range m.ToolCalls {
			names[c.ID] = c.Function.Name
			switch c.Function.Name {
			case "loom_read", "loom_inspect", "loom_eval":
				var arg struct{ ID string }
				if json.Unmarshal([]byte(c.Function.Arguments), &arg) == nil {
					refs = append(refs, task.ExtractLoomRefs("loom://"+task.NormalizeLoomID(arg.ID))...)
				}
			}
		}
		if m.Role != llm.RoleTool {
			continue
		}
		name := names[m.ToolCallID]
		if strings.HasPrefix(name, "memory_") || isResponseTool(name) {
			continue
		}
		switch name {
		case "", "task_start", "task_complete", "remember", "ask_to_user":
			continue
		}
		// Repeated reads shouldn't push a preceding edit or exit code out
		// of the checkpoint. Keep the latest occurrence of each outcome.
		result := toolOutcome(name, m.Content)
		if i := slices.Index(results, result); i >= 0 {
			results = slices.Delete(results, i, i+1)
		}
		results = append(results, result)
		if len(results) > 8 {
			results = results[1:]
		}
	}
	if len(results) > 0 {
		notes = append(notes, "Recent calls (verify uncertain effects before repeating): "+strings.Join(results, ", "))
	}
	if len(refs) > 0 {
		seen := map[string]bool{}
		var links []string
		for i := len(refs) - 1; i >= 0 && len(links) < max(1, l.chatWindow()/1024); i-- {
			if !seen[refs[i]] {
				links = append(links, "loom://"+refs[i])
				seen[refs[i]] = true
			}
		}
		slices.Reverse(links)
		notes = append(notes, "Loom: "+strings.Join(links, " "))
	}
	return strings.Join(notes, "\n")
}
