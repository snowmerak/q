package app

import (
	"context"
	"errors"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/snowmerak/q/v2/pkg/app/config"
)

// MobileWebStatus describes the desired configuration and live listener state of
// the embedded Mobile Web Rooms server.
type MobileWebStatus struct {
	Enabled      bool     `json:"enabled"`
	Running      bool     `json:"running"`
	ListenIP     string   `json:"listen_ip"`
	Port         int      `json:"port"`
	BoundAddress string   `json:"bound_address,omitempty"`
	URLs         []string `json:"urls,omitempty"`
	Error        string   `json:"error,omitempty"`
}

// DesktopStatus describes desktop-shell managed state exposed via /api/v1/health.
type DesktopStatus struct {
	Managed        bool   `json:"managed"`
	StartAtLogin   bool   `json:"start_at_login"`
	AutostartError string `json:"autostart_error,omitempty"`
}

// CurrentConfig returns the currently active validated configuration snapshot.
func (a *App) CurrentConfig() config.Config {
	return a.currentConfig()
}

// SetConfigChangeHook registers a callback invoked whenever config changes via
// HTTP PUT /api/v1/config or the config.json file watcher.
func (a *App) SetConfigChangeHook(fn func(prev, next config.Config)) {
	a.desktopMu.Lock()
	a.configChangeHook = fn
	a.desktopMu.Unlock()
}

// SetDesktopStatus updates the desktop shell metadata reported by /api/v1/health.
func (a *App) SetDesktopStatus(st DesktopStatus) {
	a.desktopMu.Lock()
	a.desktopStatus = st
	a.desktopMu.Unlock()
}

// DesktopStatus returns the latest desktop shell status snapshot.
func (a *App) DesktopStatus() DesktopStatus {
	a.desktopMu.RLock()
	defer a.desktopMu.RUnlock()
	return a.desktopStatus
}

// SetStartAtLogin updates server.start_at_login in config.json without
// restarting the server.
func (a *App) SetStartAtLogin(enabled bool) error {
	a.applyMu.Lock()
	defer a.applyMu.Unlock()

	cur := a.currentConfig()
	next := cur
	v := enabled
	next.Server.StartAtLogin = &v
	if err := config.Save(a.configPath, next); err != nil {
		return err
	}
	if a.watcher != nil {
		a.watcher.Update(next)
	}
	a.applyConfigChangeLocked(context.Background(), cur, next)
	return nil
}

// MobileWebStatus returns a thread-safe snapshot of the Mobile Web listener state.
func (a *App) MobileWebStatus() MobileWebStatus {
	cfg := a.currentConfig()
	a.mobileMu.Lock()
	mw := cfg.Server.MobileWeb
	if a.mobileDesired.ListenIP != "" || a.mobileDesired.Port != 0 {
		mw = a.mobileDesired
	}
	running := a.mobileRunning
	boundAddr := a.mobileBoundAddr
	bindErr := a.mobileErr
	a.mobileMu.Unlock()

	var urls []string
	if running && boundAddr != "" {
		urls = resolveReachableURLs(boundAddr)
	}
	return MobileWebStatus{
		Enabled:      mw.Enabled,
		Running:      running,
		ListenIP:     mw.ListenIP,
		Port:         mw.Port,
		BoundAddress: boundAddr,
		URLs:         urls,
		Error:        bindErr,
	}
}

func (a *App) applyConfigChange(ctx context.Context, prev, next config.Config) {
	a.applyMu.Lock()
	defer a.applyMu.Unlock()
	a.applyConfigChangeLocked(ctx, prev, next)
}

func (a *App) applyConfigChangeLocked(ctx context.Context, prev, next config.Config) {
	a.reloadProviders(ctx, next)
	a.reconcileMobileWeb(next)
	a.desktopMu.RLock()
	hook := a.configChangeHook
	a.desktopMu.RUnlock()
	if hook != nil {
		hook(prev, next)
	}
}

func stopMobileHTTPServer(srv *http.Server, cancel context.CancelFunc) error {
	if cancel != nil {
		cancel()
	}
	if srv == nil {
		return nil
	}
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer shutdownCancel()
	err := srv.Shutdown(shutdownCtx)
	if err != nil {
		_ = srv.Close()
	}
	return err
}

func (a *App) reconcileMobileWeb(cfg config.Config) {
	a.mobileOpMu.Lock()
	defer a.mobileOpMu.Unlock()

	mw := cfg.Server.MobileWeb
	targetAddr := mw.Address()

	a.mobileMu.Lock()
	a.mobileDesired = mw
	serving := a.mobileServing && !a.mobileClosed
	curSrv := a.mobileServer
	curCancel := a.mobileSrvCancel
	curRunning := a.mobileRunning
	curAddr := a.mobileAddr

	if !serving || !mw.Enabled {
		a.mobileGen++
		a.mobileServer = nil
		a.mobileSrvCancel = nil
		a.mobileListener = nil
		a.mobileRunning = false
		a.mobileAddr = ""
		a.mobileBoundAddr = ""
		a.mobileErr = ""
		a.mobileMu.Unlock()
		_ = stopMobileHTTPServer(curSrv, curCancel)
		return
	}

	if curRunning && curAddr == targetAddr && curSrv != nil {
		a.mobileMu.Unlock()
		return
	}

	gen := a.mobileGen + 1
	a.mobileGen = gen
	a.mobileServer = nil
	a.mobileSrvCancel = nil
	a.mobileListener = nil
	a.mobileRunning = false
	a.mobileAddr = targetAddr
	a.mobileBoundAddr = ""
	a.mobileErr = ""
	a.mobileMu.Unlock()

	_ = stopMobileHTTPServer(curSrv, curCancel)

	ln, err := net.Listen("tcp", targetAddr)
	if err != nil {
		a.logger.Warn("mobile web listener bind failed", "addr", targetAddr, "error", err)
		a.mobileMu.Lock()
		if a.mobileGen == gen {
			a.mobileErr = err.Error()
		}
		a.mobileMu.Unlock()
		return
	}

	boundAddr := ln.Addr().String()
	srvCtx, srvCancel := context.WithCancel(context.Background())
	srv := &http.Server{
		Handler:           a.MobileHandler(),
		ReadHeaderTimeout: 10 * time.Second,
		BaseContext: func(net.Listener) context.Context {
			return srvCtx
		},
	}

	a.mobileMu.Lock()
	if !a.mobileServing || a.mobileClosed || a.mobileGen != gen {
		a.mobileMu.Unlock()
		srvCancel()
		_ = ln.Close()
		return
	}
	a.mobileListener = ln
	a.mobileServer = srv
	a.mobileSrvCancel = srvCancel
	a.mobileRunning = true
	a.mobileBoundAddr = boundAddr
	a.mobileErr = ""
	a.mobileMu.Unlock()

	a.logger.Info("mobile web listener started", "addr", boundAddr)
	go func(myGen uint64, s *http.Server, l net.Listener, cancel context.CancelFunc) {
		serveErr := s.Serve(l)
		cancel()
		a.mobileMu.Lock()
		if a.mobileGen == myGen {
			a.mobileRunning = false
			a.mobileServer = nil
			a.mobileSrvCancel = nil
			a.mobileListener = nil
			a.mobileBoundAddr = ""
			if serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
				a.mobileErr = serveErr.Error()
				a.logger.Warn("mobile web server exited", "error", serveErr)
			}
		}
		a.mobileMu.Unlock()
	}(gen, srv, ln, srvCancel)
}

func (a *App) shutdownMobileWeb(ctx context.Context) error {
	a.mobileOpMu.Lock()
	defer a.mobileOpMu.Unlock()

	a.mobileMu.Lock()
	a.mobileClosed = true
	a.mobileServing = false
	a.mobileGen++
	curSrv := a.mobileServer
	curCancel := a.mobileSrvCancel
	a.mobileServer = nil
	a.mobileSrvCancel = nil
	a.mobileListener = nil
	a.mobileRunning = false
	a.mobileAddr = ""
	a.mobileBoundAddr = ""
	a.mobileErr = ""
	a.mobileMu.Unlock()

	if curCancel != nil {
		curCancel()
	}
	if curSrv == nil {
		return nil
	}
	if ctx == nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
	}
	err := curSrv.Shutdown(ctx)
	if err != nil {
		_ = curSrv.Close()
	}
	return err
}

func resolveReachableURLs(boundAddr string) []string {
	host, port, err := net.SplitHostPort(strings.TrimSpace(boundAddr))
	if err != nil || port == "" {
		return nil
	}
	ip := net.ParseIP(host)
	if ip != nil && !ip.IsUnspecified() {
		return []string{"http://" + net.JoinHostPort(ip.String(), port)}
	}
	if host != "" && ip == nil {
		return []string{"http://" + net.JoinHostPort(host, port)}
	}

	seen := make(map[string]struct{})
	var lanIPs []string
	if ifaces, err := net.Interfaces(); err == nil {
		for _, iface := range ifaces {
			if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
				continue
			}
			addrs, err := iface.Addrs()
			if err != nil {
				continue
			}
			for _, addr := range addrs {
				ipNet, ok := addr.(*net.IPNet)
				if !ok || ipNet.IP == nil {
					continue
				}
				v4 := ipNet.IP.To4()
				if v4 == nil || v4.IsLoopback() || v4.IsLinkLocalUnicast() {
					continue
				}
				s := v4.String()
				if _, dup := seen[s]; dup {
					continue
				}
				seen[s] = struct{}{}
				lanIPs = append(lanIPs, s)
			}
		}
	}
	slices.Sort(lanIPs)
	urls := make([]string, 0, len(lanIPs)+1)
	for _, s := range lanIPs {
		urls = append(urls, "http://"+net.JoinHostPort(s, port))
	}
	urls = append(urls, "http://"+net.JoinHostPort("127.0.0.1", port))
	return urls
}
