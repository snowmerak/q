package config

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/snowmerak/q/v2/internal/configwatch"
)

// Watcher observes config.json via configwatch (directory-level fsnotify with
// SHA-256 content comparison, burst coalescing, overflow rescanning, and
// fallback polling when the directory cannot be watched yet) and invokes
// onChange only when a complete candidate parses and validates cleanly.
type Watcher struct {
	path     string
	mu       sync.RWMutex
	current  Config
	onChange func(prev, next Config)
	onError  func(err error)
	inner    *configwatch.Watcher
	cancel   context.CancelFunc
	wg       sync.WaitGroup
}

func StartWatcher(ctx context.Context, path string, initial Config, onChange func(prev, next Config), onError func(err error)) (*Watcher, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	abs = filepath.Clean(abs)
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return nil, err
	}

	watchCtx, cancel := context.WithCancel(ctx)
	inner := configwatch.New(watchCtx, []string{abs}, configwatch.Options{
		Debounce: 150 * time.Millisecond,
		OnError:  onError,
	})
	w := &Watcher{
		path:     abs,
		current:  initial,
		onChange: onChange,
		onError:  onError,
		inner:    inner,
		cancel:   cancel,
	}
	w.wg.Add(1)
	go w.loop(watchCtx)
	return w, nil
}

func (w *Watcher) Current() Config {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.current
}

// Update replaces the active snapshot after a programmatic config save and
// records the new content digest so the watcher does not emit a duplicate reload.
func (w *Watcher) Update(next Config) {
	w.mu.Lock()
	w.current = next
	w.mu.Unlock()
	if w.inner != nil {
		w.inner.MarkCurrent(w.path)
	}
}

func (w *Watcher) Close() error {
	if w == nil {
		return nil
	}
	w.cancel()
	w.wg.Wait()
	return nil
}

func (w *Watcher) loop(ctx context.Context) {
	defer w.wg.Done()
	defer func() {
		if w.inner != nil {
			<-w.inner.Done()
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return
		case _, ok := <-w.inner.Changes():
			if !ok {
				return
			}
			w.reloadIfChanged()
		}
	}
}

func (w *Watcher) reloadIfChanged() {
	next, err := Load(w.path)
	if err != nil {
		if w.onError != nil {
			w.onError(err)
		}
		return
	}
	w.mu.Lock()
	prev := w.current
	w.current = next
	w.mu.Unlock()
	if w.onChange != nil {
		w.onChange(prev, next)
	}
}
