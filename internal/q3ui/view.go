package q3ui

import (
	"os"
	"slices"
	"strings"

	"github.com/snowmerak/q/v3/internal/q3"
	"github.com/snowmerak/q/v3/internal/workmedia"
	llm "github.com/snowmerak/q/v3/pkg/llm"
	"github.com/snowmerak/q/v3/pkg/memory"
)

type label struct {
	ID, Alias string
	Models    q3.AgentModels
}
type agentUsage struct {
	ID, Alias string
	Usage     []q3.Metric
	Traffic   q3.Traffic
}
type thread struct {
	ID, Project, Title string
	Pending            bool
}
type line struct {
	Attachments []workmedia.Attachment `json:",omitempty"`
	Role, Text  string
	Submitted   bool   `json:",omitempty"`
	Steps       []step `json:",omitempty"`
}

type sessionContext struct {
	q3.SessionContext
	Profile map[string]string
}

func snapshotContext(a *q3.Agent, session *q3.Session) *sessionContext {
	return &sessionContext{SessionContext: session.ContextSnapshot(), Profile: a.Profile(q3.Scope(session.Project))}
}

type view struct {
	SelectedSession                                         string
	Earlier                                                 int
	Usage, SessionUsage                                     []q3.Metric
	Compactions                                             []q3.Compaction
	Window                                                  q3.Window
	Compacted                                               int
	Revision                                                uint64
	Theme                                                   string
	IdleSeconds                                             int
	Agents                                                  []label
	Agent, Model, MemoryModel, Embedding, Search, Decisions string
	Models                                                  []string
	Sessions                                                []thread
	Messages                                                []line
	Recall                                                  []q3.Recollection
	Project, Objective, Executing                           string
	Pending, CanLearn, Native                               bool
	Profile                                                 map[string]string
	Traits                                                  []q3.Trait
	Reviews, Skills, Knowledge                              int
	LastReview                                              string
	Status                                                  status
}

func (s *Server) view(r request) view {
	v := view{Native: s.picker != nil, Model: s.cfg.LLM.Roles.ChatModel, MemoryModel: s.cfg.LLM.Roles.MemoryModel, Search: q3.SearchSettings(s.cfg).Driver, Revision: s.revision}
	if s.cfg.Q3 != nil {
		v.IdleSeconds = s.cfg.Q3.IdleSeconds
		v.Theme = s.cfg.Q3.Theme
	}
	if s.cfg.Embeddings.Enabled {
		v.Embedding = s.cfg.Embeddings.Model
	}
	if os.Getenv("Q3_DECISIONS") != "off" {
		v.Decisions = s.cfg.Decisions.DefaultModelID
	}
	v.Models = []string{}
	for _, p := range s.cfg.LLM.Providers {
		if !p.Enabled {
			continue
		}
		prefix := p.Prefix
		if prefix == "" {
			prefix = p.ID
		}
		add := func(name string) { v.Models = append(v.Models, prefix+"/"+strings.TrimPrefix(name, prefix+"/")) }
		for _, name := range p.Models {
			add(name)
		}
		for name := range p.ModelMetadata {
			add(name)
		}
	}
	for name := range s.cfg.LLM.ModelGroups {
		v.Models = append(v.Models, "group:"+name)
	}
	if v.Model != "" {
		v.Models = append(v.Models, v.Model)
	}
	slices.Sort(v.Models)
	v.Models = slices.Compact(v.Models)
	for _, a := range s.state.Agents {
		v.Agents = append(v.Agents, label{a.ID, a.Alias, a.Models})
	}
	a := s.state.Lookup(r.Agent)
	if a == nil && r.Agent == "" && len(s.state.Agents) > 0 {
		a = s.state.Agents[0]
		for _, candidate := range s.state.Agents {
			if s.agentStatus(candidate.ID).Busy {
				a = candidate
				if candidate.ID == s.lastAgent {
					break
				}
			}
		}
	}
	if a == nil {
		return v
	}
	v.Status = s.agentStatus(a.ID)
	if v.Status.Busy && v.Status.Session != "" {
		r.Session = v.Status.Session
		v.Project = s.agents[a.ID].active.project
	} else {
		v.Project = r.Project
	}
	v.Usage = a.Usage
	v.Agent = a.ID
	for i := len(a.Sessions) - 1; i >= 0; i-- {
		session := a.Sessions[i]
		t := thread{ID: session.ID, Project: session.Project, Title: "새 대화", Pending: session.Pending}
		selected := session.ID == r.Session
		if selected {
			v.SessionUsage = session.Usage
			v.Compactions = session.Compactions
			v.Window = session.Window
			v.Compacted = session.Digest.Through
			v.Recall = a.Recollections(session)
			v.Project, v.Pending, v.Objective, v.Executing = session.Project, session.Pending, session.Objective, session.Executing
		}
		for at, m := range session.History {
			if m.Role != llm.RoleUser {
				continue
			}
			if m.Content != "" {
				t.Title, _ = memory.TruncateRunes(strings.TrimSpace(strings.SplitN(m.Content, "\n", 2)[0]), 80)
				break
			}
			if attachments := session.Attachments[at]; len(attachments) > 0 {
				t.Title = attachments[0].Name
				break
			}
		}
		if selected {
			v.SelectedSession = session.ID
			page := historyPage(session, len(session.History))
			v.Messages, v.Earlier = page.Messages, page.Earlier
		}
		v.Sessions = append(v.Sessions, t)
	}
	scope := q3.Scope(v.Project)
	v.Profile = a.Profile(scope)
	v.Traits = a.Character(scope)
	for _, d := range a.Docs {
		if d.Offset != 0 || d.Scope != "general" && d.Scope != scope {
			continue
		}
		switch d.Kind {
		case "skill":
			v.Skills++
		case "knowledge":
			v.Knowledge++
		}
	}
	v.CanLearn = a.NeedsReview()
	for _, receipt := range a.Learning.History {
		if receipt.Scope == "general" || receipt.Scope == scope {
			v.Reviews++
			v.LastReview = receipt.Status
		}
	}
	return v
}

type messagePage struct {
	Earlier  int
	Messages []line
}

// Use raw history offsets as stable cursors. Keep calls and their replies
// together and avoid expanding the entire history into display steps.
func historyPage(session *q3.Session, end int) messagePage {
	const pageSize = 48
	count, start := 0, 0
	for i := end - 1; i >= 0; i-- {
		m := session.History[i]
		if (m.Role == llm.RoleUser || m.Role == llm.RoleAssistant) && (m.Content != "" || len(session.Attachments[i]) > 0) {
			if count >= pageSize && len(m.ToolCalls) == 0 {
				start = i + 1
				break
			}
			count++
			if count >= pageSize && m.Role == llm.RoleUser {
				start = i
				break
			}
		}
	}
	v := messagePage{Earlier: start}
	var steps []step
	// Calls and replies are adjacent in history. Keep unfinished calls
	// visible even if the turn stops before a final assistant message.
	indices := map[string]int{}
	flush := func() {
		if len(steps) > 0 {
			v.Messages = append(v.Messages, line{Role: "tool", Steps: steps})
			steps = nil
			clear(indices)
		}
	}
	for at := start; at < end; at++ {
		m := session.History[at]
		attachments := session.Attachments[at]
		if m.Role == llm.RoleTool {
			if i, ok := indices[m.ToolCallID]; ok {
				phase := "done"
				if steps[i].Tool == "ask_to_user" && !session.QuestionAnswered(at) {
					phase = "failed"
				}
				steps[i].finish(phase, m.Content)
				delete(indices, m.ToolCallID)
			}
			continue
		}
		if m.Role == llm.RoleUser {
			flush()
		}
		if (m.Role == llm.RoleAssistant || m.Role == llm.RoleUser) && (m.Content != "" || len(attachments) > 0) {
			v.Messages = append(v.Messages, line{Attachments: attachments, Role: string(m.Role), Text: m.Content, Steps: steps, Submitted: session.IsSubmittedAnswer(at)})
			steps = nil
			clear(indices)
		}
		for _, call := range m.ToolCalls {
			if visibleTool(call.Function.Name) {
				indices[call.ID] = len(steps)
				steps = append(steps, describeCall(call, "failed"))
			}
		}
	}
	flush()

	return v
}
