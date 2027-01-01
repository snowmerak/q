package contracttest

import (
	"bytes"
	"context"
	"errors"
	"io"
	"testing"

	"github.com/snowmerak/q/v3/pkg/storage"
)

func RunBlobContractTests(t *testing.T, newStore func(t *testing.T) storage.BlobStore) {
	t.Helper()
	ctx := context.Background()

	t.Run("put_open_delete_and_traversal_guard", func(t *testing.T) {
		bs := newStore(t)
		defer func() { _ = bs.Close() }()

		if _, _, err := bs.Put(ctx, "../escape.txt", bytes.NewBufferString("bad"), "text/plain"); !errors.Is(err, storage.ErrInvalidInput) {
			t.Fatalf("expected ErrInvalidInput on traversal key, got %v", err)
		}

		size, sum, err := bs.Put(ctx, "loom/abc123", bytes.NewBufferString("hello loom"), "text/plain")
		if err != nil || size != 10 || sum == "" {
			t.Fatalf("Put: size=%d sum=%q err=%v", size, sum, err)
		}
		rc, err := bs.Open(ctx, "loom/abc123")
		if err != nil {
			t.Fatalf("Open: %v", err)
		}
		got, _ := io.ReadAll(rc)
		_ = rc.Close()
		if string(got) != "hello loom" {
			t.Fatalf("Open content = %q", string(got))
		}
		if err := bs.Delete(ctx, "loom/abc123"); err != nil {
			t.Fatalf("Delete: %v", err)
		}
		if _, err := bs.Open(ctx, "loom/abc123"); !errors.Is(err, storage.ErrNotFound) {
			t.Fatalf("expected ErrNotFound after delete, got %v", err)
		}
	})
}
