package sqlite_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/snowmerak/q/v2/pkg/domain"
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
		`CREATE TABLE characters (id TEXT PRIMARY KEY)`,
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
	if err := db.QueryRowContext(ctx, `SELECT MAX(version) FROM schema_migrations`).Scan(&version); err != nil || version != 7 {
		t.Fatalf("schema version = %d, err=%v, want 7", version, err)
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

func TestSQLiteMigrationV5GoalsAndUsage(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "q.sqlite")
	st, err := sqlite.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	ch, err := st.Characters().Create(ctx, domain.Character{Name: "Legacy"})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, query := range []string{
		`DELETE FROM schema_migrations WHERE version >= 5`,
		`ALTER TABLE characters DROP COLUMN initial_goals_json`,
		`ALTER TABLE characters DROP COLUMN tool_access_json`,
		`ALTER TABLE characters DROP COLUMN display_role`,
		`DROP TABLE usage_events`,
	} {
		if _, err := db.ExecContext(ctx, query); err != nil {
			t.Fatal(err)
		}
	}
	st, err = sqlite.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ch, err = st.Characters().Get(ctx, ch.ID)
	if err != nil || len(ch.InitialGoals.Long) != 0 || len(ch.InitialGoals.Medium) != 0 {
		t.Fatalf("legacy character goals = %+v, err=%v", ch.InitialGoals, err)
	}
	if ch.ToolAccess != nil || !ch.ToolAccess.Allows("run_command") {
		t.Fatalf("legacy character tool access = %+v, want unrestricted", ch.ToolAccess)
	}
	if ch.Role != "" {
		t.Fatalf("legacy character role = %q, want empty", ch.Role)
	}
	ch.InitialGoals.Long = []string{"Restore the observatory"}
	if _, err := st.Characters().Update(ctx, ch); err != nil {
		t.Fatal(err)
	}
	if err := st.Tx(ctx, func(tx storage.RDBTx) error {
		return tx.Usage().Record(ctx, domain.UsageEvent{RoomID: "room", Category: "compact", Model: "m", TotalTokens: 10})
	}); err != nil {
		t.Fatal(err)
	}
	// Reapplying v5 with the column already present preserves both kinds of data.
	if _, err := db.ExecContext(ctx, `DELETE FROM schema_migrations WHERE version = 5`); err != nil {
		t.Fatal(err)
	}
	reopened, err := sqlite.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	chars, err := reopened.Characters().List(ctx)
	if err != nil || len(chars) != 1 || len(chars[0].InitialGoals.Long) != 1 || chars[0].InitialGoals.Long[0] != ch.InitialGoals.Long[0] {
		t.Fatalf("characters after reopening = %+v, err=%v", chars, err)
	}
	summary, err := reopened.Usage().Summarize(ctx, "room")
	if err != nil || summary.Totals.Calls != 1 || summary.Totals.TotalTokens != 10 || len(summary.ByCategory) != 1 || summary.ByCategory[0].Category != "compact" {
		t.Fatalf("room usage after reopening = %+v, err=%v", summary, err)
	}
}
