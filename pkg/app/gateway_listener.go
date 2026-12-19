package app

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/snowmerak/q/v2/pkg/app/config"
	"github.com/snowmerak/q/v2/pkg/llm/decisions"
	"github.com/snowmerak/q/v2/pkg/llm/gateway"
)

type gatewayStatus struct {
	Enabled bool     `json:"enabled"`
	Running bool     `json:"running"`
	NoAuth  bool     `json:"no_auth"`
	URLs    []string `json:"urls,omitempty"`
	Error   string   `json:"error,omitempty"`
}

// Configuration can arrive before StartAsync. Publish client auth and the
// provider generation together, including for requests on keep-alive sockets.
type gatewayListener struct {
	mu        sync.Mutex
	cfg       config.GatewayServerConfig
	mg        *managedGateway
	inference http.Handler
	logger    *slog.Logger
	closed    bool
	server    *http.Server
	err       error
	failed    chan error // standalone CLI only
}

func (l *gatewayListener) status() gatewayStatus {
	l.mu.Lock()
	s := gatewayStatus{Enabled: l.cfg.Enabled, NoAuth: l.cfg.NoAuth, Running: l.server != nil}
	addr := l.cfg.Address()
	if l.err != nil {
		s.Error = l.err.Error()
	}
	l.mu.Unlock()
	if s.Running {
		s.URLs = resolveReachableURLs(addr)
	}
	return s
}

func (l *gatewayListener) start(logger *slog.Logger) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.logger = logger
	l.listenLocked()
}

func (l *gatewayListener) configure(cfg config.GatewayServerConfig, mg *managedGateway, reg *decisions.Registry) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return
	}
	if l.server != nil && (!cfg.Enabled || l.cfg.Address() != cfg.Address()) {
		// Never leave the previous interface exposed after a failed rebind.
		_ = l.server.Close()
		l.server = nil
	}
	l.cfg, l.mg, l.err = cfg, mg, nil
	var gw *gateway.Gateway
	if mg != nil {
		gw = mg.gw
	}
	l.inference = gw.InferenceHandlerWithDecisions(reg)
	l.listenLocked()
}

func (l *gatewayListener) listenLocked() {
	if l.logger == nil || l.closed || !l.cfg.Enabled || l.server != nil {
		return
	}
	addr := l.cfg.Address()
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		l.failLocked(err)
		return
	}
	srv := &http.Server{ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute}
	srv.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		l.serveRequest(srv, w, r)
	})
	l.server = srv
	l.logger.Info("LLM gateway listening", "addr", addr, "no_auth", l.cfg.NoAuth)
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			l.mu.Lock()
			defer l.mu.Unlock()
			if l.server == srv {
				l.server = nil
				l.failLocked(err)
			}
		}
	}()
}

func (l *gatewayListener) failLocked(err error) {
	l.err = err
	if l.failed != nil {
		select {
		case l.failed <- err:
		default:
		}
	} else {
		l.logger.Warn("LLM gateway listener failed", "error", err)
	}
}

func (l *gatewayListener) close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.closed = true
	if l.server != nil {
		_ = l.server.Close()
		l.server = nil
	}
	l.mg = nil
	l.inference = nil
}

func (l *gatewayListener) serveRequest(srv *http.Server, w http.ResponseWriter, r *http.Request) {
	l.mu.Lock()
	current, cfg, mg, handler := l.server, l.cfg, l.mg, l.inference
	acquired := current == srv && mg.Acquire()
	l.mu.Unlock()
	if current != srv {
		http.NotFound(w, r)
		return
	}
	if acquired {
		defer mg.Release()
	}
	if !cfg.NoAuth && !validGatewayKey(r.Header.Values("Authorization"), cfg.APIKeyHashes) {
		w.Header().Set("WWW-Authenticate", `Bearer realm="Q Gateway"`)
		writeError(w, http.StatusUnauthorized, "invalid_api_key", "Missing or invalid gateway API key", false, nil)
		return
	}
	if mg != nil && !acquired {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "No LLM provider available", true, nil)
		return
	}
	// A provider's forward_headers must never receive the gateway credential.
	r.Header.Del("Authorization")
	handler.ServeHTTP(w, r)
}

func validGatewayKey(headers, hashes []string) bool {
	if len(headers) != 1 {
		return false
	}
	scheme, key, ok := strings.Cut(headers[0], " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") || key == "" || strings.ContainsAny(key, " \t") {
		return false
	}
	digest := sha256.Sum256([]byte(key))
	got := []byte(hex.EncodeToString(digest[:]))
	valid := 0
	for _, hash := range hashes {
		valid |= subtle.ConstantTimeCompare(got, []byte(hash))
	}
	return valid == 1
}
