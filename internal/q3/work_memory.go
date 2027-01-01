package q3

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	llm "github.com/snowmerak/q/v3/pkg/llm"
)

type workItem struct {
	ID     string `json:"id"`
	Text   string `json:"text"`
	Next   string `json:"next_action,omitempty"`
	Source string `json:"source,omitempty"`
	Result string `json:"result,omitempty"`
}

type workState struct {
	Revision int        `json:"revision"`
	Active   []workItem `json:"active_work,omitempty"`
	Previous []workItem `json:"previous_work,omitempty"`
	Facts    []workItem `json:"facts,omitempty"`
	Partial  bool       `json:"partial,omitempty"`
}

// A long-lived session may have more completed work than a smaller model
// can accept. Keep the authoritative state intact and project newest items.
func (w workState) view(room int) workState {
	if estimate(w) <= room {
		return w
	}
	out := workState{Revision: w.Revision, Partial: true}
	room -= estimate(out)
	take := func(items []workItem) []workItem {
		var kept []workItem
		for i := len(items) - 1; i >= 0 && room > 0; i-- {
			size := estimate(items[i]) + 1
			if size <= room {
				kept = append(kept, items[i])
				room -= size
			}
		}
		slices.Reverse(kept)
		return kept
	}
	out.Active = take(w.Active)
	out.Facts = take(w.Facts)
	out.Previous = take(w.Previous)
	return out
}

// Only the host records a coverage boundary. Model summaries are never replayed
// as state transitions, long-term learning evidence, or task completion.
type WorkMemory struct {
	workState
	Through        int    `json:",omitempty"`
	SealedRevision int    `json:",omitempty"`
	Coverage       string `json:",omitempty"`
}

// SessionContext is a read-only copy for the conversation sidebar. Keep raw
// messages, provider replay items and pending response drafts out of the API.
type SessionContext struct {
	Objective   string
	Work        workState
	Compacted   int
	Summary     map[string][]string `json:",omitempty"`
	SummaryText string              `json:",omitempty"`
	Notes       string              `json:",omitempty"`
}

func (s *Session) ContextSnapshot() SessionContext {
	w := s.Work.workState
	w.Active = slices.Clone(w.Active)
	w.Previous = slices.Clone(w.Previous)
	w.Facts = slices.Clone(w.Facts)
	d := s.Digest
	out := SessionContext{Objective: s.Objective, Work: w, Compacted: d.Through, Notes: d.Notes}
	if sections, ok := parseSections(d.Text); ok {
		out.Summary = sections
	} else {
		out.SummaryText = d.Text
	}
	return out
}

func workTools() []llm.Tool {
	define := func(name, desc string, required []string, optional ...string) llm.Tool {
		d := tool(name, desc, required...)
		fields := d.Function.Parameters["properties"].(object)
		for _, key := range optional {
			fields[key] = object{"type": "string"}
		}
		fields["expected_revision"] = object{"type": "integer", "minimum": 0}
		return d
	}
	return []llm.Tool{
		define("memory_set_active_work", "Track a session step. Omit work_id to create, supply its returned ID to update.", []string{"description"}, "work_id", "next_action"),
		define("memory_complete_work", "Record a verified result for an active work_id. Optionally open next_work. Does not close task_start.", []string{"work_id", "result"}, "next_work"),
		define("memory_record_fact", "Record a verified session fact with optional source. Supply fact_id only to correct it. Use remember for lasting preferences.", []string{"fact"}, "fact_id", "source"),
		define("memory_checkpoint", "Call alone to confirm complete session notes through this point. Use the latest revision returned by memory tools.", []string{"expected_revision"}),
	}
}

func workHash(h []llm.Message) string {
	sum := sha256.New()
	enc := json.NewEncoder(sum)
	for i := range h {
		_ = enc.Encode(h[i])
	}
	return fmt.Sprintf("%x", sum.Sum(nil))
}

type workReceipt struct {
	Revision   int    `json:"revision"`
	WorkID     string `json:"work_id,omitempty"`
	FactID     string `json:"fact_id,omitempty"`
	Checkpoint bool   `json:"checkpoint,omitempty"`
}

func (s *Session) updateWork(name string, a toolArguments, alone bool) (string, error) {
	w := &s.Work
	if a.ExpectedRevision != nil && *a.ExpectedRevision != w.Revision {
		return "", fmt.Errorf("stale session memory revision. Current revision is %d. Review current work before retrying", w.Revision)
	}
	r := workReceipt{Revision: w.Revision + 1}
	locate := func(items []workItem, id string) int {
		return slices.IndexFunc(items, func(x workItem) bool { return x.ID == id })
	}
	add := func(text, next string) {
		r.WorkID = fmt.Sprintf("w%d", r.Revision)
		w.Active = append(w.Active, workItem{ID: r.WorkID, Text: text, Next: next})
	}
	switch name {
	case "memory_set_active_work":
		if a.WorkID == "" {
			add(a.Description, a.NextAction)
		} else {
			i := locate(w.Active, a.WorkID)
			if i < 0 {
				return "", errors.New("unknown active work_id. Use a returned work_id or omit to create")
			}
			w.Active[i].Text, w.Active[i].Next = a.Description, a.NextAction
			r.WorkID = a.WorkID
		}
	case "memory_complete_work":
		i := locate(w.Active, a.WorkID)
		if i < 0 {
			return "", errors.New("use an existing active work_id from memory_set_active_work")
		}
		item := w.Active[i]
		item.Result, item.Next = a.Result, ""
		w.Active = slices.Delete(w.Active, i, i+1)
		w.Previous = append(w.Previous, item)
		if strings.TrimSpace(a.NextWork) != "" {
			add(a.NextWork, "")
		}
	case "memory_record_fact":
		r.FactID = a.FactID
		if a.FactID == "" {
			r.FactID = fmt.Sprintf("f%d", r.Revision)
			w.Facts = append(w.Facts, workItem{ID: r.FactID, Text: a.Fact, Source: a.Source})
		} else {
			i := locate(w.Facts, a.FactID)
			if i < 0 {
				return "", errors.New("unknown fact_id. Use a returned fact_id or omit to create")
			}
			w.Facts[i].Text, w.Facts[i].Source = a.Fact, a.Source
		}
	case "memory_checkpoint":
		n := len(s.History)
		if !alone || a.ExpectedRevision == nil || n < 2 || !completeGroups(s.History[:n-1]) {
			return "", errors.New("memory_checkpoint requires a standalone call with the latest expected_revision after all tool results")
		}
		if w.Revision == w.SealedRevision {
			return "", errors.New("no new session work or facts to confirm. Continue the task")
		}
		w.Through, w.SealedRevision, w.Coverage = n+1, r.Revision, workHash(s.History)
		r.Checkpoint = true
	default:
		return "", errors.New("unknown session memory operation")
	}
	w.Revision = r.Revision
	return string(promptJSON(r)), nil
}

func (s *Session) confirmedThrough() int {
	w := s.Work
	n := w.Through
	if n < 3 || n > len(s.History) || w.SealedRevision < 1 || w.SealedRevision > w.Revision {
		return 0
	}
	call, result := s.History[n-2], s.History[n-1]
	var r workReceipt
	var arg toolArguments
	if call.Role != llm.RoleAssistant || len(call.ToolCalls) != 1 || call.ToolCalls[0].Function.Name != "memory_checkpoint" ||
		result.Role != llm.RoleTool || call.ToolCalls[0].ID != result.ToolCallID ||
		json.Unmarshal([]byte(call.ToolCalls[0].Function.Arguments), &arg) != nil || arg.ExpectedRevision == nil || *arg.ExpectedRevision != w.SealedRevision-1 ||
		json.Unmarshal([]byte(result.Content), &r) != nil || !r.Checkpoint || r.Revision != w.SealedRevision ||
		!completeGroups(s.History[:n]) || workHash(s.History[:n-1]) != w.Coverage {
		return 0
	}
	return n
}
