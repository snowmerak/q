package q3

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"github.com/google/uuid"
	"github.com/snowmerak/q/v3/pkg/app/config"
	"github.com/snowmerak/q/v3/pkg/storage/blob/localfs"
	"github.com/snowmerak/q/v3/pkg/storage/rdb/sqlite"
	"github.com/snowmerak/q/v3/pkg/task"
)

// AttachTools binds a registry to one agent and project. Commands and MCP
// sessions outlive a turn. The caller closes the scoped Loom store after use.
func (l *Loop) AttachTools(ctx context.Context, cfg config.Config, commands *task.CommandManager, mcp *task.MCPManager) (func(), error) {
	if l.Agent == nil || uuid.Validate(l.Agent.ID) != nil || l.Session == nil || l.Dir == "" {
		return nil, errors.New("invalid Q3 tool scope")
	}
	root := filepath.Join(l.Dir, "loom", l.Agent.ID, Scope(l.Session.Project))
	if l.Session.Project == "" && len(cfg.Tools.MCPServers) == 0 {
		if _, err := os.Stat(root); errors.Is(err, os.ErrNotExist) {
			l.Tools = nil
			return func() {}, nil
		}
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		return nil, err
	}
	db, err := sqlite.Open(ctx, filepath.Join(root, "artifacts.sqlite"))
	if err != nil {
		return nil, err
	}
	blobs, err := localfs.Open(filepath.Join(root, "blobs"))
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	store := task.NewLoomStoreWithOptions(db, blobs, task.LoomOptions{
		MaxArtifactBytes: cfg.Storage.Blob.LoomMaxArtifactBytes,
		MaxStoreBytes:    cfg.Storage.Blob.LoomMaxStoreBytes,
	})
	browser := task.NewBrowserController(func() config.BrowserControlConfig { return cfg.Tools.BrowserControl }, nil)
	l.Tools = task.NewRegistry(task.RegistryDeps{Loom: store, Commands: commands, Browser: browser, MCP: mcp})
	return func() { l.Tools = nil; _ = blobs.Close(); _ = db.Close() }, nil
}
