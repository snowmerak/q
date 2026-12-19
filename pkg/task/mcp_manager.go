package task

import (
	"context"
	"net/http"
	"reflect"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/snowmerak/q/v2/pkg/app/config"
)

type MCPStatus struct {
	ID         string   `json:"id"`
	Transport  string   `json:"transport"`
	Auth       string   `json:"auth"`
	State      string   `json:"state"`
	Tools      int      `json:"tools"`
	Error      string   `json:"error,omitempty"`
	MemoryOnly bool     `json:"memory_only,omitempty"`
	Scopes     []string `json:"scopes,omitempty"`
	Issuers    []string `json:"issuers,omitempty"`
}

type MCPManager struct {
	change      sync.Mutex
	mu          sync.RWMutex // sessions, tools and published status only
	servers     map[string]*mcpEntry
	order       []string
	closed      bool
	dir         string
	vault       mcpVault
	transport   http.RoundTripper
	oauthClient *http.Client
	openBrowser func(string) error
}

type mcpEntry struct {
	manager *MCPManager
	config  config.MCPServerConfig
	ctx     context.Context
	cancel  context.CancelFunc
	creds   *mcpCredentials
	status  MCPStatus
	session *mcp.ClientSession
	tools   []ToolSpec
}

func NewMCPManager() *MCPManager {
	return NewMCPManagerForDataDir("")
}

// NewMCPManagerForDataDir isolates stored credentials across Q workspaces.
func NewMCPManagerForDataDir(dir string) *MCPManager {
	return &MCPManager{servers: map[string]*mcpEntry{}, dir: dir, vault: systemVault{}, transport: http.DefaultTransport, oauthClient: newOAuthClient(), openBrowser: openMCPBrowser}
}
func (m *MCPManager) entry(s config.MCPServerConfig) *mcpEntry {
	ctx, cancel := context.WithCancel(context.Background())
	state := "connecting"
	if !s.Enabled {
		state = "disabled"
	}
	return &mcpEntry{manager: m, config: s, ctx: ctx, cancel: cancel,
		creds:  &mcpCredentials{key: credentialID(m.dir, s), vault: m.vault},
		status: MCPStatus{ID: s.ID, Transport: s.Transport, Auth: s.AuthType(), State: state}}
}

func (m *MCPManager) Status() []MCPStatus {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]MCPStatus, 0, len(m.order))
	for _, id := range m.order {
		out = append(out, m.servers[id].status)
	}
	return out
}
func (m *MCPManager) Tools() []ToolSpec {
	if m == nil {
		return nil
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	var tools []ToolSpec
	for _, id := range m.order {
		e := m.servers[id]
		if e.status.State == "connected" {
			tools = append(tools, e.tools...)
		}
	}
	return tools
}
func (e *mcpEntry) active() bool {
	e.manager.mu.RLock()
	defer e.manager.mu.RUnlock()
	return e.ctx.Err() == nil && e.status.State == "connected"
}
func (e *mcpEntry) fail(err error, scope []string) {
	m := e.manager
	m.mu.Lock()
	defer m.mu.Unlock()
	if e.ctx.Err() != nil || e.status.Error != "" {
		return
	}
	code := safeMCPError(err)
	e.status.State = "error"
	switch code {
	case "auth_required", "insufficient_scope", "missing_secret":
		e.status.State = code
	}
	e.status.Error = code
	e.status.Tools = 0
	e.status.Scopes = scope
}

func (e *mcpEntry) start(ctx context.Context) {
	e.manager.mu.RLock()
	ready := e.config.Enabled && e.status.Error == "" && e.ctx.Err() == nil
	e.manager.mu.RUnlock()
	if !ready {
		return
	}
	session, tools, err := e.connect(ctx)
	if err != nil {
		e.fail(err, nil)
		return
	}
	m := e.manager
	m.mu.Lock()
	if e.ctx.Err() != nil || e.status.Error != "" {
		m.mu.Unlock()
		_ = session.Close()
		return
	}
	e.session, e.tools = session, tools
	e.status.State = "connected"
	e.status.Tools = len(tools)
	m.mu.Unlock()
}
func (e *mcpEntry) stored() bool {
	return e.config.AuthType() == "oauth" || e.config.Auth != nil && e.config.Auth.Source == "keyring"
}
func (e *mcpEntry) close() {
	e.cancel()
	if e.session != nil {
		_ = e.session.Close()
	}
}

// Withdraw all changed routes before performing network or vault operations.
// Unrelated settings saves keep existing MCP sessions and outstanding logins.
func (m *MCPManager) Configure(ctx context.Context, servers []config.MCPServerConfig) []MCPStatus {
	if m == nil {
		return nil
	}
	m.change.Lock()
	defer m.change.Unlock()
	if m.closed {
		return nil
	}
	next := map[string]*mcpEntry{}
	var order []string
	var start []*mcpEntry
	for _, s := range servers {
		order = append(order, s.ID)
		e := m.servers[s.ID]
		if e == nil || !reflect.DeepEqual(e.config, s) {
			e = m.entry(s)
			start = append(start, e)
		}
		next[s.ID] = e
	}
	m.mu.Lock()
	old := m.servers
	for id, e := range old {
		if next[id] != e {
			e.cancel()
		}
	}
	m.order, m.servers = order, next
	m.mu.Unlock()
	for id, e := range old {
		n := next[id]
		if n == e {
			continue
		}
		e.close()
		if e.stored() && (n == nil || e.creds.key != n.creds.key) {
			if err := e.creds.remove(); err != nil && n != nil {
				n.fail(err, nil)
			}
		}
	}
	for _, e := range start {
		e.start(ctx)
	}
	return m.Status()
}

func (m *MCPManager) Close() {
	if m == nil {
		return
	}
	m.change.Lock()
	defer m.change.Unlock()
	m.closed = true
	m.mu.Lock()
	old := m.servers
	for _, e := range old {
		e.cancel()
	}
	m.servers = nil
	m.order = nil
	m.mu.Unlock()
	for _, e := range old {
		e.close()
	}
}

// Action only addresses the saved server. A stale editor cannot write
// credentials to a different endpoint or a different header definition.
func (m *MCPManager) Action(ctx context.Context, id, action string, expected *config.MCPServerConfig, values map[string]string) error {
	m.change.Lock()
	defer m.change.Unlock()
	old := m.servers[id]
	if old == nil {
		return errMCPChanged
	}
	s := old.config
	if expected != nil && (expected.ID != id || expected.Transport != s.Transport || expected.URL != s.URL || !reflect.DeepEqual(expected.Auth, s.Auth)) {
		return errMCPChanged
	}
	m.mu.RLock()
	status := old.status
	m.mu.RUnlock()
	switch action {
	case "credentials":
		if expected == nil || s.Auth == nil || s.Auth.Source != "keyring" {
			return errMCPAction
		}
		if err := old.creds.saveStatic(s.Auth, values); err != nil {
			return err
		}
	case "login":
		if !s.Enabled || s.AuthType() != "oauth" {
			return errMCPAction
		}
		if status.State == "authorizing" {
			return nil
		}
	case "cancel":
		if status.State != "authorizing" {
			return errMCPAction
		}
	case "logout":
		if !old.stored() {
			return errMCPAction
		}
	case "reconnect":
		if !s.Enabled {
			return errMCPAction
		}
	default:
		return errMCPAction
	}
	e := m.entry(s)
	if action == "login" {
		e.status.State = "authorizing"
		e.status.Scopes = status.Scopes
	}
	if action == "reconnect" || action == "cancel" || action == "login" {
		e.creds = old.creds
		e.status.MemoryOnly = status.MemoryOnly
	}
	m.mu.Lock()
	old.cancel()
	m.servers[id] = e
	m.mu.Unlock()
	old.close()
	switch action {
	case "logout":
		if err := old.creds.remove(); err != nil {
			e.fail(err, nil)
			return err
		}
		if s.Enabled {
			if s.AuthType() == "oauth" {
				e.fail(errMCPAuth, nil)
			} else {
				e.fail(errMissingSecret, nil)
			}
		}
	case "login":
		go m.login(e, status.Scopes)
	default:
		e.start(ctx)
	}
	return nil
}

func (m *MCPManager) login(e *mcpEntry, scopes []string) {
	ctx, cancel := context.WithTimeout(e.ctx, 5*time.Minute)
	defer cancel()
	grant, err := e.authorize(ctx, scopes)
	m.change.Lock()
	defer m.change.Unlock()
	if m.servers[e.config.ID] != e || e.ctx.Err() != nil {
		return
	}
	if err != nil {
		e.fail(err, nil)
		return
	}
	e.creds.mu.Lock()
	e.creds.saveGrant(e, grant)
	e.creds.mu.Unlock()
	m.mu.Lock()
	e.status.State = "connecting"
	e.status.Scopes = nil
	m.mu.Unlock()
	e.start(e.ctx)
}

func MCPActionError(err error) string { return safeMCPError(err) }
