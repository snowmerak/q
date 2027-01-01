package q3ui

import (
	"context"
	"errors"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/snowmerak/q/v3/pkg/app/config"
	"github.com/snowmerak/q/v3/pkg/llm/gateway"
)

// UI turns and inbound requests share a provider cache. After a config
// change existing requests finish on their original provider generation.
type providers struct {
	once     sync.Once
	requests sync.WaitGroup
	gw       *gateway.Gateway
	handler  http.Handler
	err      error
}

func (p *providers) get(ctx context.Context, cfg config.Config) (*gateway.Gateway, error) {
	p.once.Do(func() {
		p.gw, p.err = gateway.NewPartialContext(ctx, cfg.GatewayConfig())
		if p.err == nil {
			p.handler = p.gw.InferenceHandler()
		}
	})
	return p.gw, p.err
}

func (p *providers) close() {
	if p == nil {
		return
	}
	p.requests.Wait()
	if p.gw != nil {
		_ = p.gw.Close()
	}
}

// The caller owns s.mu. Reserve the port before saving a GUI edit.
func (s *Server) bind(g config.GatewayServerConfig) (net.Listener, error) {
	if !g.Enabled || s.inference != nil && s.inference.Addr == g.Address() {
		return nil, nil
	}
	return net.Listen("tcp", g.Address())
}

func (s *Server) listenLocked(ln net.Listener) {
	g := s.cfg.Server.Gateway
	if old := s.inference; old != nil && (!g.Enabled || old.Addr != g.Address()) {
		s.inference = nil
		_ = old.Close()
	}
	if ln == nil {
		return
	}
	srv := &http.Server{Addr: g.Address(), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute}
	srv.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		if s.ctx.Err() != nil || s.inference != srv {
			s.mu.Unlock()
			http.NotFound(w, r)
			return
		}
		cfg, p := s.cfg, s.providers
		p.requests.Add(1)
		s.mu.Unlock()
		defer p.requests.Done()
		if !cfg.Server.Gateway.Authorized(r.Header.Values("Authorization")) {
			w.Header().Set("WWW-Authenticate", `Bearer realm="Q3 Gateway"`)
			http.Error(w, "invalid API key", http.StatusUnauthorized)
			return
		}
		if cfg.Server.Gateway.NoAuth && r.Header.Get("Origin") != "" {
			http.Error(w, "browser requests require authentication", http.StatusForbidden)
			return
		}
		r.Header.Del("Authorization")
		if _, err := p.get(s.ctx, cfg); err != nil {
			http.Error(w, "provider unavailable", http.StatusServiceUnavailable)
			return
		}
		p.handler.ServeHTTP(w, r)
	})
	s.inference = srv
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			s.mu.Lock()
			defer s.mu.Unlock()
			if s.inference == srv {
				s.inference = nil
				s.listenError = err.Error()
			}
		}
	}()
}
