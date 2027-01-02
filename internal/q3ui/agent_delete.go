package q3ui

import (
	"context"
	"errors"
	"io"
	"path/filepath"
	"slices"
	"time"

	"github.com/snowmerak/q/v3/internal/q3"
)

func (s *Server) deleteAgentLocked(r request) (any, error) {
	id := r.Agent
	a := s.state.Lookup(id)
	if !r.Approved || a == nil || a.ID != id || r.Text != a.Alias {
		return nil, errors.New("삭제할 에이전트를 다시 확인하세요")
	}
	slot := s.agents[id]
	if slot != nil && slot.active != nil {
		return nil, errors.New("진행 중인 작업을 먼저 중지하세요")
	}
	state, err := s.store.DeleteAgent(s.dir, id)
	if err != nil {
		return nil, err
	}
	if slot != nil {
		if slot.commands != nil {
			slot.commands.Close()
		}
		slot.library.Close()
		delete(s.agents, id)
	}
	for path := range s.loomErrors {
		if within(filepath.Join(s.dir, "loom", id), path) {
			delete(s.loomErrors, path)
		}
	}
	if s.lastAgent == id {
		s.lastAgent = ""
	}
	if s.desktop.agent == id {
		s.desktop.agent = ""
	}
	s.publish(state)
	s.revision++
	s.scheduleBackgroundLocked()
	if s.restorePosition().Agent == "" {
		next := ""
		if len(state.Agents) > 0 {
			next = state.Agents[0].ID
		}
		s.rememberPosition(next, "")
	}
	s.retryDeletesLocked()
	return data{"Agent": id}, nil
}

// Use a private library. Neither network nor recursive disk cleanup holds
// the UI lock. Retry unfinished targets on restart, reload and maintenance.
func (s *Server) retryDeletesLocked() {
	if s.ctx.Err() != nil {
		return
	}
	for id, targets := range s.state.PendingAgentDeletes {
		if s.cleaning[id] || s.state.Lookup(id) != nil {
			continue
		}
		if s.cleaning == nil {
			s.cleaning = map[string]bool{}
		}
		s.cleaning[id] = true
		cfg := s.cfg
		s.retired.Go(func() {
			defer func() { s.mu.Lock(); delete(s.cleaning, id); s.mu.Unlock() }()
			if slices.Contains(targets, "local") && q3.RemoveAgentFiles(s.dir, id) == nil {
				s.finishCleanup(id, "local")
			}
			if len(targets) == 1 && targets[0] == "local" {
				return
			}
			ctx, cancel := context.WithTimeout(s.ctx, 30*time.Second)
			defer cancel()
			lib, err := q3.NewLibrary(ctx, s.dir, cfg, io.Discard)
			if err != nil || lib == nil {
				return
			}
			defer lib.Close()
			if stamp, err := lib.RemoveAgentIndex(ctx, id, targets); err == nil && stamp != "" {
				s.finishCleanup(id, stamp)
			}
		})
	}
}

func (s *Server) finishCleanup(id, target string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if fresh, err := s.store.ConfirmAgentCleanup(s.dir, id, target); err == nil {
		s.publish(fresh)
	}
}
