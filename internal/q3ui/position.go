package q3ui

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/snowmerak/q/v3/internal/fsutil"
)

// The loopback origin changes across launches. Persist only IDs in the
// profile, and resolve the project from the live session on every restore.
type chatPosition struct{ Agent, Session string }

func (s *Server) restorePosition() request {
	var p chatPosition
	b, err := os.ReadFile(filepath.Join(s.dir, "position.json"))
	if err == nil && json.Unmarshal(b, &p) == nil {
		if a := s.state.Lookup(p.Agent); a != nil && a.ID == p.Agent {
			r := request{Agent: a.ID}
			for _, session := range a.Sessions {
				if session.ID == p.Session {
					r.Session = p.Session
					break
				}
			}
			return r
		}
	}
	return request{}
}

func (s *Server) rememberPosition(agent, session string) {
	p := chatPosition{agent, session}
	if p == s.position {
		return
	}
	b, _ := json.Marshal(p)
	if fsutil.WriteFileAtomic(filepath.Join(s.dir, "position.json"), b, 0600) == nil {
		s.position = p
	}
}
