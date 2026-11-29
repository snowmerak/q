package sqlite_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/snowmerak/q/v2/pkg/storage"
	"github.com/snowmerak/q/v2/pkg/storage/contracttest"
	"github.com/snowmerak/q/v2/pkg/storage/rdb/sqlite"
)

func TestSQLiteContract(t *testing.T) {
	contracttest.RunRDBContractTests(t, func(t *testing.T) storage.RDBStore {
		t.Helper()
		st, err := sqlite.Open(context.Background(), filepath.Join(t.TempDir(), "q.sqlite"))
		if err != nil {
			t.Fatalf("sqlite.Open: %v", err)
		}
		return st
	})
}

func TestSQLiteMigrationV4BackfillsPersonaCharacterProfiles(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "q.sqlite")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	for _, stmt := range []string{
		`CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY, applied_at INTEGER NOT NULL)`,
		`INSERT INTO schema_migrations (version, applied_at) VALUES (1, 1), (2, 2), (3, 3)`,
		`CREATE TABLE personas (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			description TEXT NOT NULL DEFAULT '',
			avatar_artifact_id TEXT NOT NULL DEFAULT '',
			is_default INTEGER NOT NULL DEFAULT 0,
			version INTEGER NOT NULL DEFAULT 1,
			created_at INTEGER NOT NULL,
			updated_at INTEGER NOT NULL,
			deleted_at INTEGER
		)`,
		`INSERT INTO personas (id, name, created_at, updated_at) VALUES ('legacy', 'Player', 1, 1)`,
	} {
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("set up v3 schema: %v", err)
		}
	}

	st, err := sqlite.Open(ctx, path)
	if err != nil {
		t.Fatalf("open v3 database: %v", err)
	}
	defer func() { _ = st.Close() }()

	var version int
	if err := db.QueryRowContext(ctx, `SELECT MAX(version) FROM schema_migrations`).Scan(&version); err != nil || version != 4 {
		t.Fatalf("schema version = %d, err=%v, want 4", version, err)
	}
	var raw string
	if err := db.QueryRowContext(ctx, `SELECT character_profiles_json FROM personas WHERE id = 'legacy'`).Scan(&raw); err != nil || raw != "{}" {
		t.Fatalf("legacy persona character_profiles_json = %q, err=%v, want {}", raw, err)
	}
	p, err := st.Personas().Get(ctx, "legacy")
	if err != nil || p.Name != "Player" || p.CharacterProfiles != nil {
		t.Fatalf("Get legacy persona: %+v err=%v", p, err)
	}
}
