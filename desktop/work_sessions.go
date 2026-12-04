package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/snowmerak/q/v2/internal/fsutil"
	"github.com/snowmerak/q/v2/pkg/app"
	"github.com/snowmerak/q/v2/pkg/app/config"
)

type sessionState string

const (
	sessionStopped  sessionState = "stopped"
	sessionStarting sessionState = "starting"
	sessionRunning  sessionState = "running"
	sessionStopping sessionState = "stopping"
)

type workSessionStatus struct {
	ID    string       `json:"id"`
	State sessionState `json:"state"`
	URL   string       `json:"url,omitempty"`
	Error string       `json:"error,omitempty"`
}

type sessionRun struct {
	state  sessionState
	app    *app.App
	url    string
	cancel context.CancelFunc
	done   chan struct{}
	err    error
}

type desktopSessions struct {
	root             string
	ctx              context.Context
	cancel           context.CancelFunc
	configureDefault func(*app.App)
	onExit           func(string, *sessionRun)

	mu         sync.Mutex
	closed     bool
	runs       map[string]*sessionRun
	lastErrors map[string]string
	wg         sync.WaitGroup
}

func newDesktopSessions(ctx context.Context, root string) *desktopSessions {
	ctx, cancel := context.WithCancel(ctx)
	return &desktopSessions{
		root: root, ctx: ctx, cancel: cancel,
		runs: make(map[string]*sessionRun), lastErrors: make(map[string]string),
	}
}

func (s *desktopSessions) list() ([]workSessionStatus, error) {
	ids, err := config.ListWorkSessions(s.root)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	statuses := make([]workSessionStatus, 0, len(ids))
	for _, id := range ids {
		status := workSessionStatus{ID: id, State: sessionStopped, Error: s.lastErrors[id]}
		if run := s.runs[id]; run != nil {
			status.State = run.state
			status.URL = run.url
		}
		statuses = append(statuses, status)
	}
	return statuses, nil
}

func (s *desktopSessions) running(id string) *sessionRun {
	s.mu.Lock()
	defer s.mu.Unlock()
	if run := s.runs[id]; run != nil && run.state == sessionRunning {
		return run
	}
	return nil
}

func (s *desktopSessions) setDefaultStartAtLogin(enabled bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if run := s.runs[config.DefaultWorkSession]; run != nil && run.state == sessionRunning {
		return run.app.SetStartAtLogin(enabled)
	}
	return nil
}

func (s *desktopSessions) start(id, listenOverride string) error {
	if id == "" {
		return errors.New("select a work session")
	}
	if _, err := config.WorkSessionDir(s.root, id); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("session %q does not exist", id)
		}
		return err
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return errors.New("Q is shutting down")
	}
	if current := s.runs[id]; current != nil {
		state := current.state
		s.mu.Unlock()
		if state == sessionRunning {
			return nil
		}
		return fmt.Errorf("session %q is %s", id, state)
	}
	ctx, cancel := context.WithCancel(s.ctx)
	run := &sessionRun{state: sessionStarting, cancel: cancel, done: make(chan struct{})}
	s.runs[id] = run
	delete(s.lastErrors, id)
	s.wg.Add(1)
	s.mu.Unlock()

	instance, err := app.Open(ctx, app.Options{DataDir: s.root, WorkSession: id, ListenOverride: listenOverride})
	if err != nil {
		if errors.Is(err, fsutil.ErrLocked) {
			err = fmt.Errorf("session %q is already running in another Q process: %w", id, err)
		}
		s.finish(id, run, err)
		return err
	}
	addr, served, err := instance.StartAsync(ctx)
	if err != nil {
		err = errors.Join(err, closeSessionApp(instance))
		s.finish(id, run, err)
		return err
	}
	if id == config.DefaultWorkSession && s.configureDefault != nil {
		s.configureDefault(instance)
	}
	s.mu.Lock()
	run.app = instance
	run.url = formatLoopbackURL(addr)
	if ctx.Err() == nil {
		run.state = sessionRunning
	}
	s.mu.Unlock()
	go func() {
		err := <-served
		s.finish(id, run, errors.Join(err, closeSessionApp(instance)))
	}()
	return ctx.Err()
}

func (s *desktopSessions) stop(id string) error {
	s.mu.Lock()
	run := s.runs[id]
	if run == nil {
		s.mu.Unlock()
		return nil
	}
	run.state = sessionStopping
	run.cancel()
	s.mu.Unlock()
	<-run.done
	return run.err
}

func (s *desktopSessions) finish(id string, run *sessionRun, err error) {
	run.cancel()
	s.mu.Lock()
	run.err = err
	delete(s.runs, id)
	if err != nil && !errors.Is(err, context.Canceled) {
		s.lastErrors[id] = err.Error()
	}
	close(run.done)
	s.mu.Unlock()
	if run.app != nil && s.onExit != nil {
		s.onExit(id, run)
	}
	s.wg.Done()
}

func (s *desktopSessions) close() {
	s.mu.Lock()
	s.closed = true
	s.cancel()
	s.mu.Unlock()
	s.wg.Wait()
}

func closeSessionApp(instance *app.App) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return instance.Close(ctx)
}
