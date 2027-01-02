// Package q3ui serves the Q3 application on a private loopback listener.
package q3ui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/snowmerak/q/v3/internal/fsutil"
	"github.com/snowmerak/q/v3/internal/q3"
	"github.com/snowmerak/q/v3/internal/workmedia"
	"github.com/snowmerak/q/v3/pkg/app/config"
	"github.com/snowmerak/q/v3/pkg/task"
	q3web "github.com/snowmerak/q/v3/web/q3"
)

type Picker func(directory bool) (string, error)

type Server struct {
	ctx            context.Context
	cancel         context.CancelFunc
	lock           *fsutil.InstanceLock
	dir, host, key string
	http           *http.Server
	stopped        chan error
	picker         Picker
	cfg            config.Config
	// Providers are shared. Mutable tool and search clients belong to each agent.
	client                   q3.ChatClient
	providers                *providers
	inference                *http.Server
	watcher                  *config.Watcher
	revision                 uint64
	listenError, configError string
	pendingReload            bool
	retired                  sync.WaitGroup
	mcp                      *task.MCPManager
	mcpReady                 chan struct{}
	mcpScope, mcpError       string

	mu         sync.Mutex
	state      *q3.State // last committed state, read-only during an operation
	store      q3.AgentStore
	agents     map[string]*agentSlot
	lastAgent  string
	position   chatPosition
	cleaning   map[string]bool
	loomErrors map[string]string
	desktop    desktopState
}

// DataDirectory resolves the same profile for the desktop instance ID and file lock.
func DataDirectory(dir string) (string, error) {
	if dir == "" {
		dir = os.Getenv("Q3_DATA_DIR")
	}
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(home, ".q3")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	return q3.Project(dir)
}

func Open(parent context.Context, dir string, pick Picker) (*Server, error) {
	assets, err := q3web.Assets()
	if err != nil {
		return nil, err
	}
	dir, err = DataDirectory(dir)
	if err != nil {
		return nil, err
	}
	lock, err := fsutil.AcquireInstanceLock(filepath.Join(dir, "q3.lock"))
	if err != nil {
		return nil, fmt.Errorf("Q3 데이터 폴더를 열 수 없습니다. 다른 Q3 창이나 CLI를 확인하세요. %w", err)
	}
	ok := false
	defer func() {
		if !ok {
			_ = lock.Release()
		}
	}()
	cfg, err := q3.LoadConfig(dir)
	if err != nil {
		return nil, err
	}
	state, err := q3.Load(dir)
	if err != nil {
		return nil, err
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(parent)
	s := &Server{ctx: ctx, cancel: cancel, lock: lock, dir: dir, cfg: cfg, state: state, picker: pick, host: listener.Addr().String(), key: uuid.NewString(), stopped: make(chan error, 1)}
	s.http = &http.Server{Handler: s.handler(http.FileServerFS(assets)), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, IdleTimeout: time.Minute}
	if err = s.startConfig(); err != nil {
		_ = listener.Close()
		s.Close()
		ok = true
		return nil, err
	}
	ok = true
	s.retired.Go(s.runLoomGC)
	go func() { s.stopped <- s.http.Serve(listener) }()
	go func() { <-ctx.Done(); _ = s.http.Close() }()
	return s, nil
}

func (s *Server) URL() string { return "http://" + s.host + "/#" + s.key }
func (s *Server) Wait() error {
	err := <-s.stopped
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
func (s *Server) Close() {
	s.cancel()
	if s.watcher != nil {
		_ = s.watcher.Close()
	}
	_ = s.http.Close()
	s.mu.Lock()
	s.stopBackgroundTimerLocked()
	var pending []chan struct{}
	for _, slot := range s.agents {
		if slot.active != nil {
			pending = append(pending, slot.active.done)
		}
	}
	if s.inference != nil {
		_ = s.inference.Close()
		s.inference = nil
	}
	s.mu.Unlock()
	for _, done := range pending {
		<-done
	}
	for _, slot := range s.agents {
		if slot.commands != nil {
			slot.commands.Close()
		}
		slot.library.Close()
	}
	s.providers.close()
	s.retired.Wait()
	s.mcp.Close()
	_ = s.lock.Release()
}

type request struct {
	files                                                  []workmedia.File
	attachments                                            []workmedia.Attachment
	Remember                                               bool
	ImageMaxEdge                                           int
	Offset                                                 int
	Revision                                               uint64
	AgentModels                                            *q3.AgentModels
	Settings                                               *settings
	Action, Agent, Session, Project, Model, Text, ID, Kind string
	Directory, Approved, Refresh                           bool
}
type data = map[string]any

func (s *Server) handler(files http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; frame-ancestors 'none'; base-uri 'none'; form-action 'none'; object-src 'none'")
		if r.Host != s.host {
			http.Error(w, "invalid host", http.StatusForbidden)
			return
		}
		if r.URL.Path != "/api" {
			files.ServeHTTP(w, r)
			return
		}
		if r.Method != "POST" || r.Header.Get("Authorization") != "Bearer "+s.key || r.Header.Get("Origin") != "http://"+s.host {
			http.Error(w, "접속 주소를 다시 열어 주세요.", http.StatusForbidden)
			return
		}
		var req request
		if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
			var err error
			req, err = readMedia(w, r)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
		} else if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20)).Decode(&req); err != nil {
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}
		result, err := s.handle(r.Context(), req)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(result)
	})
}

func (s *Server) handle(ctx context.Context, r request) (any, error) {
	if r.Action == "catalog" {
		return s.catalog(ctx, r.Refresh)
	}
	if r.Action == "embeddingModels" {
		s.mu.Lock()
		cfg := s.cfg.Embeddings
		s.mu.Unlock()
		if r.Settings != nil {
			cfg = r.Settings.Embedding
		}
		return standaloneModels(ctx, cfg)
	}
	if r.Action == "probe" {
		s.mu.Lock()
		c, err := s.candidate(r.Settings)
		s.mu.Unlock()
		if err != nil {
			return nil, err
		}
		ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
		defer cancel()
		name, err := q3.ProbeSearch(ctx, s.dir, c)
		return data{"Index": name}, err
	}
	if r.Action == "pick" && s.picker != nil {
		path, err := s.picker(r.Directory)
		return data{"Path": path}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ctx.Err() != nil {
		return nil, context.Canceled
	}
	slot := s.agents[r.Agent]
	switch r.Action {
	case "questionExchange":
		if r.Agent != "" && r.Session != "" && slot != nil && slot.active != nil && slot.status.Session == r.Session {
			if pair, ok := slot.active.exchanges[r.ID]; ok {
				return pair, nil
			}
		}
		return nil, errors.New("이 대화에서 답변을 찾을 수 없습니다")
	case "sessionContext":
		if r.Agent != "" && r.Session != "" && slot != nil && slot.active != nil && slot.active.memory != nil && slot.status.Session == r.Session {
			return slot.active.memory, nil
		}
		if a := s.state.Lookup(r.Agent); a != nil && a.ID == r.Agent {
			for _, session := range a.Sessions {
				if session.ID == r.Session {
					return snapshotContext(a, session), nil
				}
			}
		}
		return nil, errors.New("선택한 에이전트의 대화를 찾을 수 없습니다")
	case "statistics":
		// Only the published snapshot is visible, including during a turn.
		rows := make([]agentUsage, 0, len(s.state.Agents))
		for _, a := range s.state.Agents {
			rows = append(rows, agentUsage{ID: a.ID, Alias: a.Alias, Usage: a.Usage, Traffic: a.Traffic})
		}
		return data{"Now": time.Now().UnixMilli(), "Agents": rows}, nil
	case "loom":
		return s.loom(ctx, r)
	case "loomGCPreview", "loomGC":
		if s.running() {
			return nil, errors.New("진행 중인 작업이 끝난 뒤 Loom을 정리하세요")
		}
		return s.loom(ctx, r)
	case "mcpStatus":
		return s.mcpStatus(), nil
	case "mcpAction":
		return s.mcpActionLocked(r)
	case "settings":
		return s.settings(), nil
	case "revision":
		st := s.agentStatus(r.Agent)
		review := ""
		if st.Action == "idle" || st.Action == "deleteSession" {
			review = st.ID
		}
		return data{"Revision": s.revision, "BackgroundReview": review, "Error": s.configError, "Listener": s.listenError}, nil
	case "activity":
		return s.activity(), nil
	case "status":
		return s.agentStatus(r.Agent), nil
	case "project":
		path, err := q3.Project(r.Project)
		if err != nil {
			return nil, errors.New("열 수 있는 프로젝트 폴더를 선택하세요")
		}
		if path == "" || within(s.dir, path) || within(path, s.dir) {
			return nil, errors.New("프로젝트와 Q3 데이터 폴더는 겹칠 수 없습니다")
		}
		return data{"Path": path}, nil
	case "olderMessages":
		if a := s.state.Lookup(r.Agent); a != nil && a.ID == r.Agent {
			for _, session := range a.Sessions {
				if session.ID == r.Session && r.Offset > 0 && r.Offset <= len(session.History) {
					return historyPage(session, r.Offset), nil
				}
			}
		}
		return nil, errors.New("이전 대화를 불러올 수 없습니다")
	case "view", "restore":
		if r.Action == "restore" {
			r = s.restorePosition()
		}
		v := s.view(r)
		if r.Remember && v.Agent != "" {
			session := v.SelectedSession
			if v.Status.Busy && v.Status.Session != "" {
				session = v.Status.Session
			}
			s.rememberPosition(v.Agent, session)
		}
		if s.desktop.tray && !s.desktop.hidden {
			s.desktop.agent = v.Agent
		}
		return v, nil
	case "idle":
		if s.desktop.hidden || slot != nil && slot.active != nil {
			return s.agentStatus(r.Agent), nil
		}
	case "stop", "answer":
		if slot == nil || slot.active == nil {
			return nil, errors.New("이미 끝난 작업입니다")
		}
		op, st := slot.active, &slot.status
		if r.Action == "stop" && r.ID == st.ID {
			op.cancel()
			return data{}, nil
		}
		if r.Action == "answer" && st.Prompt != nil && r.ID == st.Prompt.ID {
			op.answer <- r
			st.Prompt = nil
			return data{}, nil
		}
		return nil, errors.New("대기 중인 요청이 바뀌었습니다")
	}
	if r.Action == "create" {
		r.Agent, slot = "", nil
	}
	if slot != nil && slot.active != nil && slot.status.Action == "idle" {
		op := slot.active
		op.cancel()
		s.mu.Unlock()
		select {
		case <-op.done:
		case <-ctx.Done():
		}
		s.mu.Lock()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	if slot != nil && slot.active != nil {
		return nil, errors.New("이 에이전트에 진행 중인 작업이 있습니다")
	}
	if s.ctx.Err() != nil {
		return nil, context.Canceled
	}
	if r.Action == "configure" {
		if s.running() {
			return nil, errors.New("모든 에이전트의 작업이 끝난 뒤 설정을 저장하세요")
		}
		return s.saveSettings(r.Settings)
	}
	if r.Action == "deleteAgent" {
		return s.deleteAgentLocked(r)
	}
	return s.start(r)
}

func (s *Server) services(ctx context.Context, loop *q3.Loop) error {
	loop.Client = s.client
	if loop.Client == nil {
		g, err := s.providers.get(s.ctx, s.cfg)
		if err != nil {
			return err
		}
		loop.Client = g
	}
	if s.client == nil {
		lengths := s.providers.gw.ContextLengths(ctx, loop.Model, loop.ReviewModel)
		loop.ChatWindow, loop.ReviewWindow = lengths[loop.Model], lengths[loop.ReviewModel]
	}
	return nil
}

func (s *Server) openLibrary(ctx context.Context, slot *agentSlot) {
	if slot.library == nil {
		lib, err := q3.NewLibrary(ctx, s.dir, s.cfg, io.Discard)
		if err != nil {
			s.warn(slot, "검색 연결 실패 · "+err.Error())
		}
		slot.library = lib
	}
}
