// Package storage defines the metadata and blob stores used by Loom.
package storage

import (
	"context"
	"errors"
	"github.com/snowmerak/q/v3/pkg/domain"
	"io"
)

var (
	ErrInvalidInput  = errors.New("storage: invalid input")
	ErrNotFound      = errors.New("storage: not found")
	ErrAlreadyExists = errors.New("storage: already exists")
)

type ArtifactStore interface {
	Create(context.Context, domain.Artifact) error
	Get(context.Context, string) (domain.Artifact, error)
	Touch(context.Context, string, int64) error
	TotalBytes(context.Context) (int64, error)
}

type BlobStore interface {
	Put(ctx context.Context, key string, r io.Reader, mediaType string) (size int64, sha256Hex string, err error)
	Open(ctx context.Context, key string) (io.ReadCloser, error)
	Delete(ctx context.Context, key string) error
	Close() error
}
