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
	llm "github.com/snowmerak/q/v3/pkg/llm"
)

type prompt struct {
	ID, Question, Tool, Arguments string
	AutoGuard                     bool
}

type status struct {
	ContextVersion                                   int       `json:",omitempty"`
	Lines                                            []line    `json:",omitempty"`
	Window                                           q3.Window `json:",omitzero"`
	Phase, Preview                                   string
	Steps                                            []step
	ID, Action, Agent, Session, Text, Error, Warning string
	Busy                                             bool
	Prompt                                           *prompt
}
type operation struct {
	memory  *sessionContext
	project string
	cancel  context.CancelFunc
	done    chan struct{}
	answer  chan request
}

func within(parent, child string) bool {
	rel, err := filepath.Rel(parent, child)
	return err == nil && filepath.IsLocal(rel)
}

func (s *Server) start(r request) (any, error) {
	// The worker uses a private state while the previous snapshot stays
	// available to the UI. No uncommitted tool output is sent to the page.
	state, err := q3.Load(s.dir)
	if err != nil {
		return nil, err
	}
	if r.Action == "create" {
		a, err := state.Create(r.Text)
		if err != nil {
			return nil, err
		}
		s.state = state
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
		s.state = state
		return data{"Agent": a.ID}, nil
	}
	if r.Action == "agentName" {
		if err := state.SetName(a, r.Text); err != nil {
			return nil, err
		}
		s.state = state
		return data{"Name": a.Profile("general")["name"]}, nil
	}
	if r.Action == "agentModels" {
		if r.AgentModels == nil {
			return nil, errors.New("기본 모델 설정을 확인하세요")
		}
		if err := state.SetModels(a, *r.AgentModels); err != nil {
			return nil, err
		}
		s.state = state
		return a.Models, nil
	}
	loop := &q3.Loop{State: state, Agent: a, Dir: s.dir, Output: io.Discard}
	loop.ConfigureModels(s.cfg, r.Model)
	switch r.Action {
	case "send", "resume", "cancel", "compact", "recover":
		if r.Action != "send" && r.Session == "" {
			return nil, errors.New("대화를 선택하세요")
		}
		if r.Action == "send" && strings.TrimSpace(r.Text) == "" {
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
		if r.Action != "cancel" {
			scope := a.ID + "/" + q3.Scope(session.Project)
			if s.mcpScope != "" && s.mcpScope != scope && len(s.cfg.Tools.MCPServers) > 0 {
				s.configureMCPLocked(s.cfg.Tools.MCPServers, true)
			}
			s.mcpScope = scope
		}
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
	op := &operation{cancel: cancel, done: make(chan struct{})}
	if loop.Session != nil {
		op.project = loop.Session.Project
		op.memory = snapshotContext(a, loop.Session)
	}
	s.stopBackgroundTimerLocked()
	s.active = op
	if s.desktop.tray {
		s.desktop.agent = a.ID
	}
	s.status = status{ID: uuid.NewString(), Action: r.Action, Agent: a.ID, Session: r.Session, Busy: true}
	if r.Action == "send" {
		s.status.Text = r.Text
	}
	initial := s.status
	go func() {
		defer close(op.done)
		defer cancel()
		loop.Progress = s.progress
		// The worker owns the mutable session. Publish copies only when
		// relevant tools finish or the compaction boundary advances.
		loop.ToolProgress = func(c llm.ToolCall, phase, result string) {
			s.toolProgress(c, phase, result)
			name := c.Function.Name
			if phase == "done" && loop.Session != nil && (name == "task_start" || name == "task_complete" || name == "remember" || strings.HasPrefix(name, "memory_")) {
				memory := snapshotContext(a, loop.Session)
				s.mu.Lock()
				op.memory = memory
				s.status.ContextVersion++
				s.mu.Unlock()
			}
		}
		loop.WindowProgress = func(w q3.Window) {
			s.mu.Lock()
			s.status.Window = w
			if op.memory != nil && op.memory.Compacted != loop.Session.Digest.Through {
				op.memory = snapshotContext(a, loop.Session)
				s.status.ContextVersion++
			}
			s.mu.Unlock()
		}
		err := s.execute(ctx, r, loop, op)
		s.mu.Lock()
		defer s.mu.Unlock()
		if fresh, loadErr := q3.Load(s.dir); loadErr == nil {
			s.state = fresh
		} else if err == nil {
			err = loadErr
		}
		s.status.Busy = false
		s.status.Lines = nil
		s.status.Window = q3.Window{}
		s.status.Phase, s.status.Preview, s.status.Steps = "", "", nil
		s.status.Prompt = nil
		s.status.Text = ""
		if err != nil && !errors.Is(err, context.Canceled) {
			s.status.Error = err.Error()
		}
		s.active = nil
		if r.Action != "idle" && r.Action != "learn" && err == nil {
			s.scheduleBackgroundLocked()
		}
		if s.pendingReload && s.ctx.Err() == nil {
			s.reloadLocked()
		}
	}()
	return initial, nil
}

func (s *Server) progress(phase, value string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := &s.status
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

func (s *Server) warn(msg string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.status.Warning = msg
}

func (s *Server) execute(ctx context.Context, r request, l *q3.Loop, op *operation) error {
	if r.Action == "deleteSession" {
		if err := l.State.Save(); err != nil {
			return err
		}
		if len(l.Agent.PendingArchiveDeletes) > 0 {
			cleanup, cancel := context.WithTimeout(ctx, 8*time.Second)
			defer cancel()
			s.openLibrary(cleanup)
			err := s.library.FlushArchiveDeletes(cleanup, l.Agent)
			if err != nil || len(l.Agent.PendingArchiveDeletes) > 0 {
				s.warn("대화를 삭제했습니다. 검색 서버에 남은 원문은 해당 색인에 다시 동기화할 때 삭제합니다.")
			}
			if err := l.State.Save(); err != nil {
				s.warn("대화를 삭제했지만 색인 정리 상태를 저장하지 못했습니다. 다음 동기화 때 재시도합니다.")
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
	if err := s.services(ctx, l, !review); err != nil {
		return err
	}
	if review {
		reason := "explicit"
		if r.Action == "idle" {
			reason = "idle"
		}
		return l.Reflect(ctx, reason)
	}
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
		if s.mcpReady != nil {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-s.mcpReady:
			}
		}
		closeTools, err := l.AttachTools(ctx, s.cfg, s.commands, s.mcp)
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
			if s.active != op || wait.Err() != nil || ctx.Err() != nil {
				s.mu.Unlock()
				return request{}, context.Canceled
			}
			p.AutoGuard = p.Tool != "" && s.cfg.Q3 != nil && s.cfg.Q3.ToolApproval == "auto"
			answers := make(chan request, 1)
			op.answer = answers
			s.status.Prompt = &p
			s.mu.Unlock()
			defer func() {
				s.mu.Lock()
				if s.status.Prompt == &p {
					s.status.Prompt = nil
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
		if err := l.Turn(ctx, input); err != nil {
			return err
		}
	}
	if l.Library != nil {
		if !review && r.Action != "index" {
			s.progress("index", "")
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
			s.warn(fmt.Sprintf("색인 대기 중 · %v", err))
			return l.State.Save()
		}
		return l.State.Save()
	}
	return nil
}
