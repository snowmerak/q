package q3ui

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/snowmerak/q/v3/internal/q3"
	"github.com/snowmerak/q/v3/pkg/storage/blob/localfs"
	"github.com/snowmerak/q/v3/pkg/storage/rdb/sqlite"
	"github.com/snowmerak/q/v3/pkg/task"
)

// Caller holds the UI lock, so this uses the same committed agent snapshot
// as view. The client never supplies a store path or a blob key.
func (s *Server) loom(ctx context.Context, r request) (any, error) {
	a := s.state.Lookup(r.Agent)
	if a == nil || a.ID != r.Agent || r.Offset < 0 {
		return nil, errors.New("저장소 범위를 확인하세요")
	}
	project := r.Project
	if slot := s.agents[a.ID]; r.Session != "" && slot != nil && slot.active != nil && slot.status.Session == r.Session {
		// The first turn may have stored artifacts before its new session
		// exists in the published snapshot. Use the worker's fixed scope.
		project = slot.active.project
		if r.Project != "" && r.Project != project {
			return nil, errors.New("저장소 범위를 확인하세요")
		}
	} else if r.Session != "" {
		sess, err := a.Session(r.Session, project)
		if err != nil {
			return nil, err
		}
		project = sess.Project
	}
	return s.loomScope(ctx, r, a, q3.Scope(project))
}

func (s *Server) loomScope(ctx context.Context, r request, a *q3.Agent, scope string) (any, error) {
	root := filepath.Join(s.dir, "loom", a.ID, scope)
	path := filepath.Join(root, "artifacts.sqlite")
	cfg := s.cfg.Storage.Blob
	result := data{"Limit": cfg.LoomMaxStoreBytes, "Bytes": 0, "GC": cfg.LoomGC, "GCError": s.loomErrors[root]}
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		if r.Action != "loom" {
			return task.LoomGCResult{}, nil
		}
		return result, nil
	} else if err != nil {
		return nil, err
	}
	db, err := sqlite.Open(ctx, path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = db.Close() }()
	if r.ID != "" || r.Action != "loom" {
		blobs, err := localfs.Open(filepath.Join(root, "blobs"))
		if err != nil {
			return nil, err
		}
		defer func() { _ = blobs.Close() }()
		store := task.NewLoomStoreWithOptions(db, blobs, a.LoomOptions(cfg, scope))
		switch r.Action {
		case "loomGCPreview":
			return store.Collect(ctx, true, "")
		case "loomGC":
			out, err := store.Collect(ctx, false, r.ID)
			if err == nil {
				delete(s.loomErrors, root)
			}
			return out, err
		case "loomAutoGC":
			return nil, store.AutoGC(ctx)
		}
		art, text, more, err := store.ReadRange(ctx, r.ID, int64(r.Offset), 32<<10)
		if err != nil {
			return nil, err
		}
		if more {
			// Leave a partial UTF-8 character for the next page.
			for i := len(text) - 1; i >= 0 && i >= len(text)-utf8.UTFMax; i-- {
				if utf8.RuneStart(text[i]) {
					if !utf8.FullRuneInString(text[i:]) {
						text = text[:i]
					}
					break
				}
			}
		}
		return data{"Preview": strings.ToValidUTF8(text, "�"), "More": more, "Next": r.Offset + len(text), "Size": art.ByteSize}, nil
	}
	used, err := db.TotalBytes(ctx)
	if err != nil {
		return nil, err
	}
	result["Bytes"] = used
	page, err := db.Recent(ctx, r.Offset)
	if err != nil {
		return nil, err
	}
	result["More"] = len(page) > 50
	var entries []data
	for _, art := range page[:min(50, len(page))] {
		meta := map[string]any{}
		_ = json.Unmarshal([]byte(art.SourceMetaJSON), &meta)
		entries = append(entries, data{"ID": art.ID, "Size": art.ByteSize, "Time": art.CreatedAt, "Tool": meta["tool"]})
	}
	result["Entries"] = entries
	return result, nil
}

func (s *Server) runLoomGC() {
	ticker := time.NewTicker(15 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-ticker.C:
			s.mu.Lock()
			s.retryDeletesLocked()
			s.mu.Unlock()
			s.sweepLoom()
		}
	}
}

// Include scopes whose last session was deleted. Never follow a directory
// entry supplied by an API client or sweep from a stale agent snapshot.
func (s *Server) sweepLoom() {
	s.mu.Lock()
	if s.running() || s.cfg.Storage.Blob.LoomGC.Disabled {
		s.mu.Unlock()
		return
	}
	var agents []string
	for _, a := range s.state.Agents {
		agents = append(agents, a.ID)
	}
	s.mu.Unlock()
	for _, id := range agents {
		base := filepath.Join(s.dir, "loom", id)
		dirs, err := os.ReadDir(base)
		if err != nil {
			continue
		}
		for _, entry := range dirs {
			scope := entry.Name()
			if !entry.IsDir() || scope != "general" && uuid.Validate(scope) != nil {
				continue
			}
			s.mu.Lock()
			if s.ctx.Err() != nil || s.running() || s.cfg.Storage.Blob.LoomGC.Disabled {
				s.mu.Unlock()
				return
			}
			if a := s.state.Lookup(id); a != nil && a.ID == id {
				root := filepath.Join(base, scope)
				_, err := s.loomScope(s.ctx, request{Action: "loomAutoGC"}, a, scope)
				if err != nil {
					if s.loomErrors == nil {
						s.loomErrors = map[string]string{}
					}
					s.loomErrors[root] = err.Error()
				} else {
					delete(s.loomErrors, root)
				}
			}
			s.mu.Unlock()
		}
	}
}
