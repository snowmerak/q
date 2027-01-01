package sqlite

import (
	"path/filepath"
	"testing"

	"github.com/snowmerak/q/v3/pkg/domain"
)

func TestLoomOnlySchema(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "artifacts.sqlite")
	db, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	var tables string
	if err := db.db.QueryRowContext(ctx, "SELECT group_concat(name) FROM (SELECT name FROM sqlite_master WHERE type='table' ORDER BY name)").Scan(&tables); err != nil || tables != "artifacts,loom_gc_pending" {
		t.Fatalf("tables: %s, error: %v", tables, err)
	}
	a := domain.Artifact{ID: "test", Kind: domain.ArtifactKindLoom, ByteSize: 120}
	if err := db.Create(ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reopened.Close() }()
	if n, err := reopened.TotalBytes(ctx); err != nil || n != 120 {
		t.Fatalf("size: %d, error: %v", n, err)
	}
}
