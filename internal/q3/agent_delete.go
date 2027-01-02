package q3

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"

	"github.com/google/uuid"
)

// Agent deletion and its cleanup queue are a single atomic state change.
// Other agents may checkpoint concurrently, so always edit the latest state.
func (w *AgentStore) updateAgents(dir string, update func(*State) error) (*State, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	s, err := Load(dir)
	if err != nil {
		return nil, err
	}
	if err = update(s); err != nil {
		return nil, err
	}
	if err = s.Save(); err != nil {
		return nil, err
	}
	w.version++
	return s, nil
}

func (w *AgentStore) DeleteAgent(dir, id string) (*State, error) {
	return w.updateAgents(dir, func(s *State) error {
		at := slices.IndexFunc(s.Agents, func(a *Agent) bool { return a.ID == id })
		if at < 0 || uuid.Validate(id) != nil {
			return errors.New("삭제할 에이전트를 찾을 수 없습니다")
		}
		a := s.Agents[at]
		targets := map[string]bool{"local": true}
		for _, d := range a.Docs {
			targets[d.Indexed] = true
		}
		for _, d := range a.Revisions {
			targets[d.Indexed] = true
		}
		for stamp := range a.PendingArchiveDeletes {
			targets[stamp] = true
		}
		for _, stamp := range a.Indexes {
			targets[stamp] = true
		}
		if s.PendingAgentDeletes == nil {
			s.PendingAgentDeletes = map[string][]string{}
		}
		for stamp := range targets {
			if stamp != "" {
				s.PendingAgentDeletes[id] = append(s.PendingAgentDeletes[id], stamp)
			}
		}
		s.Agents = slices.Delete(s.Agents, at, at+1)
		return nil
	})
}

// A completed target may safely be retried if persistence failed.
func (w *AgentStore) ConfirmAgentCleanup(dir, id, target string) (*State, error) {
	return w.updateAgents(dir, func(s *State) error {
		if s.Lookup(id) != nil {
			return errors.New("agent still active")
		}
		pending := slices.DeleteFunc(s.PendingAgentDeletes[id], func(v string) bool { return v == target })
		if len(pending) == 0 {
			delete(s.PendingAgentDeletes, id)
		} else {
			s.PendingAgentDeletes[id] = pending
		}
		return nil
	})
}

func RemoveAgentFiles(dir, id string) error {
	if uuid.Validate(id) != nil {
		return errors.New("invalid agent")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	for _, folder := range []string{"attachments", "loom"} {
		info, err := root.Lstat(folder)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return errors.New("invalid storage directory")
		}
		if err = root.RemoveAll(filepath.Join(folder, id)); err != nil {
			return err
		}
	}
	return nil
}

func (l *Library) RemoveAgentIndex(ctx context.Context, id string, targets []string) (string, error) {
	if l == nil || l.search == nil || uuid.Validate(id) != nil {
		return "", errors.New("search unavailable")
	}
	stamp := l.search.stamp()
	if !slices.Contains(targets, stamp) {
		return "", nil
	}
	return stamp, l.search.deleteMatching(ctx, id, nil)
}
