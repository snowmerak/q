package q3ui

import "time"

// Login startup belongs to the Windows user, not the portable Q3 profile.
type loginStartup interface {
	enabled() (bool, error)
	set(enabled bool) (undo func() error, err error)
}

// Accessed under Server.mu. Only the selected agent may use an idle interval.
type desktopState struct {
	tray, hidden bool
	login        loginStartup
	agent        string
	timer        *time.Timer
}

// EnableTray is called only when the desktop can offer a way back to the window.
func (s *Server) EnableTray(startHidden bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.desktop.tray = true
	s.desktop.hidden = startHidden
	s.desktop.login = newLoginStartup()
}

// HideToTray reports whether to suppress the native close event.
func (s *Server) HideToTray() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.desktop.tray || s.cfg.Q3 == nil || s.cfg.Q3.QuitOnClose || s.ctx.Err() != nil {
		return false
	}
	if !s.desktop.hidden {
		s.desktop.hidden = true
		s.scheduleBackgroundLocked()
	}
	return true
}

func (s *Server) Foreground() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.desktop.hidden = false
	s.stopBackgroundTimerLocked()
}

func (s *Server) stopBackgroundTimerLocked() {
	if timer := s.desktop.timer; timer != nil {
		timer.Stop()
		s.desktop.timer = nil
	}
}

// WebView timers may be suspended while hidden. Schedule one review per idle
// interval and run it through the same cancellable worker as foreground reviews.
func (s *Server) scheduleBackgroundLocked() {
	s.stopBackgroundTimerLocked()
	if !s.desktop.hidden || s.running() || s.ctx.Err() != nil || s.cfg.Q3 == nil || s.cfg.Q3.IdleSeconds <= 0 || s.agentStatus(s.desktop.agent).Error != "" {
		return
	}
	agent := s.desktop.agent
	a := s.state.Lookup(agent)
	if agent == "" || a == nil || !a.NeedsReview() {
		return
	}
	var timer *time.Timer
	timer = time.AfterFunc(time.Duration(s.cfg.Q3.IdleSeconds)*time.Second, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		// Stop may race a callback waiting for the mutex.
		if s.desktop.timer != timer {
			return
		}
		s.desktop.timer = nil
		if !s.desktop.hidden || s.ctx.Err() != nil || s.running() || s.desktop.agent != agent {
			return
		}
		if _, err := s.start(request{Action: "idle", Agent: agent}); err != nil {
			if slot := s.agents[agent]; slot != nil {
				slot.status.Error = err.Error()
			}
		}
	})
	s.desktop.timer = timer
}
