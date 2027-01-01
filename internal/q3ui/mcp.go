package q3ui

import (
	"errors"

	"github.com/snowmerak/q/v3/pkg/app/config"
	"github.com/snowmerak/q/v3/pkg/task"
)

// Publish a barrier under s.mu. Connect and close transports outside it, in
// configuration order. A turn never sees tools from a superseded connection.
func (s *Server) scheduleMCPLocked(work func()) {
	prev := s.mcpReady
	done := make(chan struct{})
	s.mcpReady = done
	s.retired.Go(func() {
		defer close(done)
		if prev != nil {
			<-prev
		}
		work()
	})
}

func (s *Server) configureMCPLocked(servers []config.MCPServerConfig, reset bool) {
	old := s.mcp
	if old == nil || reset {
		s.mcp = task.NewMCPManagerForDataDir(s.dir)
	}
	manager := s.mcp
	if old == nil && len(servers) == 0 {
		return
	}
	s.scheduleMCPLocked(func() {
		if old != manager {
			old.Close()
		}
		if s.ctx.Err() == nil {
			manager.Configure(s.ctx, servers)
		}
	})
}

func (s *Server) mcpBusy() bool {
	if s.mcpReady == nil {
		return false
	}
	select {
	case <-s.mcpReady:
		return false
	default:
		return true
	}
}

func (s *Server) mcpStatus() data {
	if s.mcpBusy() {
		return data{"Busy": true}
	}
	if s.mcp == nil {
		return data{"Busy": false, "Servers": []task.MCPStatus{}}
	}
	return data{"Busy": false, "Servers": s.mcp.Status(), "Error": s.mcpError}
}

func (s *Server) mcpActionLocked(r request) (any, error) {
	if s.mcpBusy() || s.running() {
		return nil, errors.New("작업이나 연결이 끝난 뒤 다시 시도하세요")
	}
	if r.Revision != s.revision {
		return nil, errors.New("설정이 바뀌었습니다. 다시 불러오세요")
	}
	switch r.Kind {
	case "reconnect", "login", "cancel", "logout":
	default:
		return nil, errors.New("지원하지 않는 MCP 작업입니다")
	}
	for _, server := range s.cfg.Tools.MCPServers {
		if server.ID != r.ID || !server.Enabled {
			continue
		}
		manager := s.mcp
		s.scheduleMCPLocked(func() {
			if err := manager.Action(s.ctx, r.ID, r.Kind, &server, nil); err != nil {
				s.mu.Lock()
				s.mcpError = task.MCPActionError(err)
				s.mu.Unlock()
			}
		})
		s.mcpError = ""
		return data{}, nil
	}
	return nil, errors.New("저장된 MCP 서버를 선택하세요")
}

// Reuse the configured transport while the scope is unchanged. When an
// overlapping agent still owns it, its worker retires it after the turn.
func (s *Server) bindMCPLocked(op *operation, scope string) {
	if len(s.cfg.Tools.MCPServers) == 0 {
		return
	}
	if s.mcpScope != "" && s.mcpScope != scope {
		for _, other := range s.agents {
			if other.active != nil && other.active.mcp == s.mcp {
				s.mcp = nil
				break
			}
		}
		s.configureMCPLocked(s.cfg.Tools.MCPServers, true)
	}
	s.mcpScope = scope
	op.mcp, op.mcpReady = s.mcp, s.mcpReady
}
