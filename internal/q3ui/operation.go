package q3ui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/snowmerak/q/v3/internal/q3"
	"github.com/snowmerak/q/v3/internal/workmedia"
	llm "github.com/snowmerak/q/v3/pkg/llm"
	"github.com/snowmerak/q/v3/pkg/task"
)

type prompt struct {
	ID, Question, Tool, Arguments string
	AutoGuard                     bool
}

type status struct {
	Attachments                                      []workmedia.Attachment `json:",omitempty"`
	RestoreDraft                                     bool                   `json:",omitempty"`
	ContextVersion                                   int                    `json:",omitempty"`
	Lines                                            []line                 `json:",omitempty"`
	Window                                           q3.Window              `json:",omitzero"`
	Phase, Preview                                   string
	Steps                                            []step
	ID, Action, Agent, Session, Text, Error, Warning string
	Busy                                             bool
	Prompt                                           *prompt
}
type agentSlot struct {
	status   status
	active   *operation
	library  *q3.Library
	commands *task.CommandManager
}

type operation struct {
	slot      *agentSlot
	mcp       *task.MCPManager
	mcpReady  chan struct{}
	exchanges map[string]exchange
	memory    *sessionContext
	project   string
	cancel    context.CancelFunc
	done      chan struct{}
	answer    chan request
}

// These helpers are called under Server.mu. The unscoped status is for
// single-agent callers. All interactive requests carry an explicit agent ID.
func (s *Server) agentStatus(id string) status {
	if id == "" {
		id = s.lastAgent
	}
	if slot := s.agents[id]; slot != nil {
		return slot.status
	}
	return status{}
}

func (s *Server) running() bool {
	for _, slot := range s.agents {
		if slot.active != nil {
			return true
		}
	}
	return false
}

type activity struct {
	Action, Session string
	Waiting         bool
}

func (s *Server) activity() map[string]activity {
	out := make(map[string]activity)
	for id, slot := range s.agents {
		if slot.active != nil {
			st := slot.status
			out[id] = activity{st.Action, st.Session, st.Prompt != nil}
		}
	}
	return out
}

// Do not publish another worker's intermediate checkpoints as chat history.
// Its live status already supplies those messages until that worker finishes.
func (s *Server) publish(state *q3.State) {
	for i, a := range state.Agents {
		if slot := s.agents[a.ID]; slot != nil && slot.active != nil {
			state.Agents[i] = s.state.Lookup(a.ID)
		}
	}
	s.state = state
}

func within(parent, child string) bool {
	rel, err := filepath.Rel(parent, child)
	return err == nil && filepath.IsLocal(rel)
}

func (s *Server) start(r request) (any, error) {
	// The worker uses a private state while the previous snapshot stays
	// available to the UI. No uncommitted tool output is sent to the page.
	state, err := s.store.Load(s.dir, r.Agent)
	if err != nil {
		return nil, err
	}
	if r.Action == "create" {
		a, err := state.Create(r.Text)
		if err != nil {
			return nil, err
		}
		s.publish(state)
		return data{"Agent": a.ID}, nil
	}
	a := state.Lookup(r.Agent)
	if a == nil || a.ID != r.Agent {
		return nil, errors.New("에이전트를 선택하세요")
	}
	if r.Action == "rename" {
		if err := state.Rename(a, r.Text); err != nil {
			return nil, err
		}
		s.publish(state)
		return data{"Agent": a.ID}, nil
	}
	if r.Action == "agentName" {
		if err := state.SetName(a, r.Text); err != nil {
			return nil, err
		}
		s.publish(state)
		return data{"Name": a.Profile("general")["name"]}, nil
	}
	if r.Action == "agentModels" {
		if r.AgentModels == nil {
			return nil, errors.New("기본 모델 설정을 확인하세요")
		}
		if err := state.SetModels(a, *r.AgentModels); err != nil {
			return nil, err
		}
		s.publish(state)
		return a.Models, nil
	}
	if s.agents == nil {
		s.agents = make(map[string]*agentSlot)
	}
	slot := s.agents[a.ID]
	if slot == nil {
		slot = &agentSlot{}
		s.agents[a.ID] = slot
	}
	if slot.active != nil {
		return nil, errors.New("이 에이전트에 진행 중인 작업이 있습니다")
	}
	newSession := r.Action == "send" && r.Session == ""
	loop := &q3.Loop{State: state, Agent: a, Dir: s.dir, Output: io.Discard}
	loop.ConfigureModels(s.cfg, r.Model)
	switch r.Action {
	case "send", "resume", "cancel", "compact", "recover":
		if r.Action != "send" && r.Session == "" {
			return nil, errors.New("대화를 선택하세요")
		}
		if r.Action == "send" && strings.TrimSpace(r.Text) == "" && len(r.files) == 0 {
			return nil, errors.New("메시지를 입력하세요")
		}
		if r.Action != "cancel" && loop.Model == "" {
			return nil, errors.New("대화 모델을 지정하세요")
		}
		project, err := q3.Project(r.Project)
		if err != nil {
			return nil, err
		}
		session, err := a.Session(r.Session, project)
		if err != nil {
			return nil, err
		}
		if session.Project != "" && (within(s.dir, session.Project) || within(session.Project, s.dir)) {
			return nil, errors.New("프로젝트와 Q3 데이터 폴더는 겹칠 수 없습니다")
		}
		if r.Action == "send" && session.Pending {
			return nil, errors.New("먼저 중단된 요청을 이어가거나 취소하세요")
		}
		r.Session = session.ID
		loop.Session = session
	case "deleteSession":
		if err := a.DeleteSession(r.Session); err != nil {
			return nil, err
		}
	case "idle", "learn":
		if !a.Idle() {
			return nil, errors.New("열린 작업을 먼저 완료하거나 취소하세요")
		}
	case "index":
		if r.Kind != "skill" && r.Kind != "knowledge" {
			return nil, errors.New("unknown document kind")
		}
	default:
		return nil, errors.New("unknown action")
	}

	ctx, cancel := context.WithCancel(s.ctx)
	op := &operation{slot: slot, cancel: cancel, done: make(chan struct{})}
	if loop.Session != nil {
		op.project = loop.Session.Project
		op.memory = snapshotContext(a, loop.Session)
		if r.Action != "cancel" {
			if slot.commands == nil {
				slot.commands = task.NewCommandManager(0)
			}
			s.bindMCPLocked(op, a.ID+"/"+q3.Scope(loop.Session.Project))
		}
	}
	s.stopBackgroundTimerLocked()
	slot.active = op
	s.lastAgent = a.ID
	if r.Action == "send" {
		s.rememberPosition(a.ID, r.Session)
	}
	if s.desktop.tray {
		s.desktop.agent = a.ID
	}
	slot.status = status{ID: uuid.NewString(), Action: r.Action, Agent: a.ID, Session: r.Session, Busy: true}
	if r.Action == "send" {
		slot.status.Text = r.Text
		slot.status.Attachments = r.attachments
	}
	initial := slot.status
	go func() {
		defer close(op.done)
		defer cancel()
		loop.Progress = func(phase, value string) { s.progress(slot, phase, value) }
		// The worker owns the mutable session. Publish copies only when
		// relevant tools finish or the compaction boundary advances.
		loop.ToolProgress = func(c llm.ToolCall, phase, result string) {
			s.toolProgress(slot, c, phase, result)
			name := c.Function.Name
			if phase == "done" && loop.Session != nil && (name == "task_start" || name == "task_complete" || name == "remember" || strings.HasPrefix(name, "memory_")) {
				memory := snapshotContext(a, loop.Session)
				s.mu.Lock()
				op.memory = memory
				slot.status.ContextVersion++
				s.mu.Unlock()
			}
		}
		loop.WindowProgress = func(w q3.Window) {
			s.mu.Lock()
			slot.status.Window = w
			if op.memory != nil && op.memory.Compacted != loop.Session.Digest.Through {
				op.memory = snapshotContext(a, loop.Session)
				slot.status.ContextVersion++
			}
			s.mu.Unlock()
		}
		before := 0
		if len(r.files) > 0 {
			before = len(loop.Session.History)
		}
		err := s.execute(ctx, r, loop, op)
		restore := len(r.files) > 0 && err != nil && len(loop.Session.History) == before
		if restore && newSession && len(a.Sessions) > 0 && a.Sessions[len(a.Sessions)-1] == loop.Session {
			// A rejected first message should not leave an empty conversation.
			a.Sessions = a.Sessions[:len(a.Sessions)-1]
			err = errors.Join(err, loop.State.Save())
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		slot.active = nil
		if op.mcp != nil && op.mcp != s.mcp {
			s.retired.Go(func() {
				if op.mcpReady != nil {
					<-op.mcpReady
				}
				op.mcp.Close()
			})
		}
		if fresh, loadErr := s.store.Load(s.dir, a.ID); loadErr == nil {
			s.publish(fresh)
		} else if err == nil {
			err = loadErr
		}
		slot.status.Busy = false
		slot.status.Lines = nil
		slot.status.Window = q3.Window{}
		slot.status.Phase, slot.status.Preview, slot.status.Steps = "", "", nil
		slot.status.Prompt = nil
		slot.status.Text = ""
		slot.status.Attachments = nil
		slot.status.RestoreDraft = restore
		if err != nil && !errors.Is(err, context.Canceled) {
			slot.status.Error = err.Error()
		}
		if r.Action != "idle" && r.Action != "learn" && err == nil {
			s.scheduleBackgroundLocked()
		}
		if s.pendingReload && s.ctx.Err() == nil {
			s.reloadLocked()
		}
	}()
	return initial, nil
}

func (s *Server) progress(slot *agentSlot, phase, value string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := &slot.status
	switch phase {
	case "plain", "submitted":
		st.Lines = append(st.Lines, line{Role: "assistant", Text: value, Steps: st.Steps, Submitted: phase == "submitted"})
		st.Preview, st.Steps = "", nil
	case "index":
		st.Phase = phase
	case "preview":
		st.Preview = value
	default:
		st.Phase = phase
		st.Preview = ""
	}
}

func (s *Server) warn(slot *agentSlot, msg string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	slot.status.Warning = msg
}

func (s *Server) execute(ctx context.Context, r request, l *q3.Loop, op *operation) error {
	slot := op.slot
	if r.Action == "deleteSession" {
		if err := l.State.Save(); err != nil {
			return err
		}
		if err := q3.RemoveMedia(s.dir, l.Agent.ID, r.Session); err != nil && !errors.Is(err, os.ErrNotExist) {
			s.warn(slot, "대화를 삭제했지만 첨부파일을 정리하지 못했습니다 · "+err.Error())
		}
		if len(l.Agent.PendingArchiveDeletes) > 0 {
			cleanup, cancel := context.WithTimeout(ctx, 8*time.Second)
			defer cancel()
			s.openLibrary(cleanup, slot)
			err := slot.library.FlushArchiveDeletes(cleanup, l.Agent)
			if err != nil || len(l.Agent.PendingArchiveDeletes) > 0 {
				s.warn(slot, "대화를 삭제했습니다. 검색 서버에 남은 원문은 해당 색인에 다시 동기화할 때 삭제합니다.")
			}
			if err := l.State.Save(); err != nil {
				s.warn(slot, "대화를 삭제했지만 색인 정리 상태를 저장하지 못했습니다. 다음 동기화 때 재시도합니다.")
			}
		}
		return nil
	}
	if r.Action == "cancel" {
		return l.Cancel()
	}
	review := r.Action == "learn" || r.Action == "idle"
	if review && !l.Agent.NeedsReview() {
		return nil
	}
	if err := s.services(ctx, l); err != nil {
		return err
	}
	if review {
		l.Library = slot.library
		reason := "explicit"
		if r.Action == "idle" {
			reason = "idle"
		}
		return l.Reflect(ctx, reason)
	}
	s.openLibrary(ctx, slot)
	l.Library = slot.library
	if r.Action == "index" {
		if l.Library == nil {
			return errors.New("검색 서버를 설정한 뒤 다시 시도하세요")
		}
		path, err := filepath.Abs(r.Text)
		if err != nil {
			return err
		}
		path, err = filepath.EvalSymlinks(path)
		if err != nil {
			return err
		}
		info, err := os.Stat(path)
		if err != nil {
			return err
		}
		if within(s.dir, path) || !info.Mode().IsRegular() || info.Size() > 16<<20 {
			return errors.New("Q3 데이터 폴더 밖의 16MB 이하 텍스트 파일을 선택하세요")
		}
		body, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if !utf8.Valid(body) || strings.TrimSpace(string(body)) == "" {
			return errors.New("UTF-8 텍스트 파일을 선택하세요")
		}
		project, err := q3.Project(r.Project)
		if err != nil {
			return err
		}
		l.Agent.Add(r.Kind, q3.Scope(project), path, string(body))
		if err = l.State.Save(); err != nil {
			return err
		}
	} else {
		if op.mcpReady != nil {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-op.mcpReady:
			}
		}
		closeTools, err := l.AttachTools(ctx, s.cfg, slot.commands, op.mcp)
		if err != nil {
			if r.Action == "compact" && ctx.Err() == nil {
				// A detached summary needs no tool registry.
				return l.Compact(ctx)
			}
			return err
		}
		defer closeTools()
		if r.Action == "compact" {
			return l.Compact(ctx)
		}
		ask := func(wait context.Context, p prompt) (request, error) {
			p.ID = uuid.NewString()
			s.mu.Lock()
			if slot.active != op || wait.Err() != nil || ctx.Err() != nil {
				s.mu.Unlock()
				return request{}, context.Canceled
			}
			p.AutoGuard = p.Tool != "" && s.cfg.Q3 != nil && s.cfg.Q3.ToolApproval == "auto"
			answers := make(chan request, 1)
			op.answer = answers
			slot.status.Prompt = &p
			s.mu.Unlock()
			defer func() {
				s.mu.Lock()
				if slot.status.Prompt == &p {
					slot.status.Prompt = nil
				}
				s.mu.Unlock()
			}()
			select {
			case answer := <-answers:
				if err := ctx.Err(); err != nil {
					return request{}, err
				}
				return answer, nil
			case <-ctx.Done():
				return request{}, ctx.Err()
			case <-wait.Done():
				return request{}, wait.Err()
			}
		}
		l.ACPApprove = func(wait context.Context, details string) bool {
			reply, err := ask(wait, prompt{Tool: "ACP · " + l.Model, Arguments: details})
			return err == nil && reply.Approved
		}
		l.Ask = func(question string) (string, error) {
			reply, err := ask(ctx, prompt{Question: question})
			return reply.Text, err
		}
		l.Approve = func(name, args string) (bool, error) {
			reply, err := ask(ctx, prompt{Tool: name, Arguments: args})
			return reply.Approved, err
		}
		input := r.Text
		if r.Action == "recover" {
			if err := l.Recover(r.Text); err != nil {
				return err
			}
		}
		if r.Action == "resume" || r.Action == "recover" {
			input = ""
		}
		var turnErr error
		if len(r.files) > 0 {
			turnErr = l.SendMedia(ctx, input, r.files, r.attachments)
		} else {
			turnErr = l.Turn(ctx, input)
		}
		if turnErr != nil {
			return turnErr
		}
	}
	if l.Library != nil {
		if !review && r.Action != "index" {
			s.progress(slot, "index", "")
		}
		var err error
		if r.Action == "index" {
			err = l.Library.Sync(l.Meter(ctx), l.Agent, false)
		} else {
			err = l.Library.SyncTurn(l.Meter(ctx), l.Agent)
		}
		if err != nil {
			if r.Action == "index" {
				return err
			}
			s.warn(slot, fmt.Sprintf("색인 대기 중 · %v", err))
			return l.State.Save()
		}
		return l.State.Save()
	}
	return nil
}
