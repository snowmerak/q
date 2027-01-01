package sqlite

import (
	"context"
	"errors"

	"github.com/snowmerak/q/v3/pkg/domain"
)

// LoomArtifacts returns the complete scope, not just the current GUI page.
func (s *Store) LoomArtifacts(ctx context.Context) ([]domain.Artifact, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, blob_key, byte_size, source_meta_json, pinned, created_at
		FROM artifacts WHERE kind=? ORDER BY created_at, id`, domain.ArtifactKindLoom)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var result []domain.Artifact
	for rows.Next() {
		var a domain.Artifact
		if err := rows.Scan(&a.ID, &a.BlobKey, &a.ByteSize, &a.SourceMetaJSON, &a.Pinned, &a.CreatedAt); err != nil {
			return nil, err
		}
		result = append(result, a)
	}
	return result, rows.Err()
}

// Commit metadata removal and the unlink queue together. A crash or a locked
// file can leave pending work, but never a live row pointing at a deleted file.
func (s *Store) RemoveLoom(ctx context.Context, victims []domain.Artifact) ([]string, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	for _, a := range victims {
		res, err := tx.ExecContext(ctx, `DELETE FROM artifacts WHERE id=? AND kind=? AND pinned=0 AND blob_key=? AND created_at=?`,
			a.ID, domain.ArtifactKindLoom, a.BlobKey, a.CreatedAt)
		if err != nil {
			return nil, err
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			return nil, errors.New("정리 대상이 변경되었습니다. 다시 조회하세요")
		}
		if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO loom_gc_pending(blob_key) VALUES (?)", a.BlobKey); err != nil {
			return nil, err
		}
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM loom_gc_pending WHERE blob_key IN (SELECT blob_key FROM artifacts)"); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, "SELECT blob_key FROM loom_gc_pending")
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var keys []string
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			return nil, err
		}
		keys = append(keys, key)
	}
	return keys, rows.Err()
}

func (s *Store) FinishLoomGC(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM loom_gc_pending")
	return err
}

func (s *Store) PendingLoomGC(ctx context.Context) (int, error) {
	var count int
	err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM loom_gc_pending").Scan(&count)
	return count, err
}
