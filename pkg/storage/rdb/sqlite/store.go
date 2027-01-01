package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"

	"github.com/snowmerak/q/v3/pkg/domain"
	"github.com/snowmerak/q/v3/pkg/storage"
)

type Store struct{ db *sql.DB }

func Open(ctx context.Context, path string) (*Store, error) {
	clean := strings.TrimSpace(path)
	if clean == "" {
		return nil, fmt.Errorf("%w: sqlite path is required", storage.ErrInvalidInput)
	}
	if clean != ":memory:" && !strings.HasPrefix(clean, "file:") {
		if err := os.MkdirAll(filepath.Dir(clean), 0o755); err != nil {
			return nil, fmt.Errorf("create sqlite parent dir: %w", err)
		}
	}
	db, err := sql.Open("sqlite", clean)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)

	pragmas := []string{
		`PRAGMA journal_mode = WAL`,
		`PRAGMA foreign_keys = ON`,
		`PRAGMA busy_timeout = 5000`,
		`PRAGMA synchronous = NORMAL`,
	}
	for _, pragma := range pragmas {
		if _, err := db.ExecContext(ctx, pragma); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("sqlite %s: %w", pragma, err)
		}
	}
	if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS artifacts (
				id TEXT PRIMARY KEY,
				kind TEXT NOT NULL,
				media_type TEXT NOT NULL,
				byte_size INTEGER NOT NULL,
				sha256 TEXT NOT NULL,
				blob_key TEXT NOT NULL,
				source_meta_json TEXT NOT NULL DEFAULT '{}',
				pinned INTEGER NOT NULL DEFAULT 0,
				created_at INTEGER NOT NULL,
				last_accessed_at INTEGER NOT NULL
			)`); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("create Loom metadata: %w", err)
	}
	if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS loom_gc_pending (blob_key TEXT PRIMARY KEY)`); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("create Loom GC queue: %w", err)
	}
	return &Store{db: db}, nil
}

func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

func (r *Store) TotalBytes(ctx context.Context) (int64, error) {
	var size int64
	err := r.db.QueryRowContext(ctx, "SELECT COALESCE(SUM(size),0) FROM (SELECT MAX(byte_size) AS size FROM artifacts WHERE kind=? GROUP BY blob_key)", domain.ArtifactKindLoom).Scan(&size)
	return size, err
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func intToBool(i int) bool { return i != 0 }

func mapSQLiteErr(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, sql.ErrNoRows) {
		return storage.ErrNotFound
	}
	msg := err.Error()
	if strings.Contains(msg, "UNIQUE constraint failed") || strings.Contains(msg, "PRIMARY KEY") {
		return fmt.Errorf("%w: %v", storage.ErrAlreadyExists, err)
	}
	return err
}

func (r *Store) Create(ctx context.Context, a domain.Artifact) error {
	now := domain.NowMS()
	if a.CreatedAt == 0 {
		a.CreatedAt = now
	}
	if a.LastAccessedAt == 0 {
		a.LastAccessedAt = a.CreatedAt
	}
	if a.SourceMetaJSON == "" {
		a.SourceMetaJSON = "{}"
	}
	_, err := r.db.ExecContext(ctx,
		`INSERT INTO artifacts (id, kind, media_type, byte_size, sha256, blob_key, source_meta_json, pinned, created_at, last_accessed_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		a.ID, string(a.Kind), a.MediaType, a.ByteSize, a.SHA256, a.BlobKey, a.SourceMetaJSON, boolToInt(a.Pinned), a.CreatedAt, a.LastAccessedAt,
	)
	return mapSQLiteErr(err)
}

func (r *Store) Get(ctx context.Context, id string) (domain.Artifact, error) {
	var a domain.Artifact
	var kind string
	var pinned int
	err := r.db.QueryRowContext(ctx,
		`SELECT id, kind, media_type, byte_size, sha256, blob_key, source_meta_json, pinned, created_at, last_accessed_at
		 FROM artifacts WHERE id = ?`, id,
	).Scan(&a.ID, &kind, &a.MediaType, &a.ByteSize, &a.SHA256, &a.BlobKey, &a.SourceMetaJSON, &pinned, &a.CreatedAt, &a.LastAccessedAt)
	if err != nil {
		return domain.Artifact{}, mapSQLiteErr(err)
	}
	a.Kind = domain.ArtifactKind(kind)
	a.Pinned = intToBool(pinned)
	return a, nil
}

func (r *Store) Touch(ctx context.Context, id string, accessedAt int64) error {
	res, err := r.db.ExecContext(ctx, `UPDATE artifacts SET last_accessed_at = ? WHERE id = ?`, accessedAt, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return storage.ErrNotFound
	}
	return nil
}

// Recent returns one bounded page. Stable tie-breaking matters for batch spills.
func (s *Store) Recent(ctx context.Context, offset int) ([]domain.Artifact, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id, byte_size, created_at, source_meta_json FROM artifacts WHERE kind=? ORDER BY created_at DESC, id DESC LIMIT 51 OFFSET ?", domain.ArtifactKindLoom, offset)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var result []domain.Artifact
	for rows.Next() {
		var a domain.Artifact
		if err := rows.Scan(&a.ID, &a.ByteSize, &a.CreatedAt, &a.SourceMetaJSON); err != nil {
			return nil, err
		}
		result = append(result, a)
	}
	return result, rows.Err()
}
