package q3

import (
	"context"
	"encoding/json"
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
	store := task.NewLoomStoreWithOptions(db, blobs, l.Agent.LoomOptions(cfg.Storage.Blob, Scope(l.Session.Project)))
	browser := task.NewBrowserController(func() config.BrowserControlConfig { return cfg.Tools.BrowserControl }, nil)
	l.Tools = task.NewRegistry(task.RegistryDeps{Loom: store, Commands: commands, Browser: browser, MCP: mcp})
	return func() { l.Tools = nil; _ = blobs.Close(); _ = db.Close() }, nil
}

// Resolve roots at collection time. A CLI loop may span many turns and
// a GUI worker can have newer references than the published snapshot.
func (a *Agent) LoomOptions(c config.BlobConfig, scope string) task.LoomOptions {
	return task.LoomOptions{
		MaxArtifactBytes: c.LoomMaxArtifactBytes, MaxStoreBytes: c.LoomMaxStoreBytes, GC: c.LoomGC,
		Roots: func() task.LoomRoots {
			var texts, ids []string
			pending := map[string]bool{}
			for _, s := range a.Sessions {
				if Scope(s.Project) != scope {
					continue
				}
				// A crash can leave a spill on disk before its tool reply was saved.
				if s.Pending && s.TurnID != "" {
					pending[s.TurnID] = true
				}
				texts = append(texts, s.Digest.memo(), s.Objective)
				texts = append(texts, s.Clarifications...)
				for _, m := range s.History {
					texts = append(texts, m.Content)
					for _, call := range m.ToolCalls {
						texts = append(texts, call.Function.Arguments)
						switch call.Function.Name {
						case "loom_read", "loom_eval", "loom_inspect":
							var arg struct{ ID string }
							if json.Unmarshal([]byte(call.Function.Arguments), &arg) == nil {
								ids = append(ids, task.NormalizeLoomID(arg.ID))
							}
						}
					}
				}
			}
			for _, d := range a.Docs {
				if d.Scope == scope || d.Scope == "general" {
					texts = append(texts, d.Text)
				}
			}
			for _, f := range a.Facts {
				if f.Active && (f.Scope == scope || f.Scope == "general") {
					texts = append(texts, f.Value, f.Source)
				}
			}
			for _, key := range []string{"general", scope} {
				if book := a.Learning.Books[key]; book != nil {
					b, _ := json.Marshal(book)
					texts = append(texts, string(b))
				}
			}
			return task.LoomRoots{IDs: append(ids, task.ExtractLoomRefs(texts...)...), PendingTurns: pending}
		},
	}
}
