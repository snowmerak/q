package main

import (
	"context"
	"log"
	"path/filepath"
	"sync"
	"time"

	"github.com/snowmerak/q/v2/internal/configwatch"
)

const configReloadDebounce = 200 * time.Millisecond

type configWatcher struct {
	configPath string
	inner      *configwatch.Watcher
	cancel     context.CancelFunc
	closeOnce  sync.Once
}

func newConfigWatcher(path string) (*configWatcher, error) {
	absolutePath, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	cleanPath := filepath.Clean(absolutePath)
	ctx, cancel := context.WithCancel(context.Background())
	inner := configwatch.New(ctx, []string{cleanPath}, configwatch.Options{
		Debounce: configReloadDebounce,
		OnError: func(err error) {
			log.Printf("configuration watcher: %v", err)
		},
	})
	return &configWatcher{configPath: cleanPath, inner: inner, cancel: cancel}, nil
}

func (w *configWatcher) Run(ctx context.Context, reload func(context.Context)) {
	workerContext, cancelWorker := context.WithCancel(ctx)
	reloadRequests := make(chan struct{}, 1)
	workerDone := make(chan struct{})
	go func() {
		defer close(workerDone)
		for {
			select {
			case <-workerContext.Done():
				return
			case <-reloadRequests:
				reload(workerContext)
			}
		}
	}()
	defer func() {
		cancelWorker()
		<-workerDone
	}()

	for {
		select {
		case <-ctx.Done():
			return
		case _, ok := <-w.inner.Changes():
			if !ok {
				return
			}
			select {
			case reloadRequests <- struct{}{}:
			default:
			}
		}
	}
}

func (w *configWatcher) Close() error {
	w.closeOnce.Do(func() {
		w.cancel()
		<-w.inner.Done()
	})
	return nil
}
