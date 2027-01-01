package q3ui

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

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
	if r.Session != "" {
		sess, err := a.Session(r.Session, project)
		if err != nil {
			return nil, err
		}
		project = sess.Project
	}
	root := filepath.Join(s.dir, "loom", a.ID, q3.Scope(project))
	path := filepath.Join(root, "artifacts.sqlite")
	result := data{"Limit": s.cfg.Storage.Blob.LoomMaxStoreBytes, "Bytes": 0}
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return result, nil
	} else if err != nil {
		return nil, err
	}
	db, err := sqlite.Open(ctx, path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = db.Close() }()
	if r.ID != "" {
		blobs, err := localfs.Open(filepath.Join(root, "blobs"))
		if err != nil {
			return nil, err
		}
		defer func() { _ = blobs.Close() }()
		store := task.NewLoomStore(db, blobs, 0)
		_, text, more, err := store.ReadRange(ctx, r.ID, 0, 32<<10)
		if err != nil {
			return nil, err
		}
		return data{"Preview": strings.ToValidUTF8(text, "�"), "More": more}, nil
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
