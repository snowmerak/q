package task

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sync"
	"time"

	"github.com/snowmerak/q/v3/pkg/domain"
	"github.com/snowmerak/q/v3/pkg/storage"
)

// The UI opens separate handles for previews. Serialize sweeping with reads
// across these short-lived stores; Q3 holds the profile's process lock.
var loomFiles sync.RWMutex

type loomGCStore interface {
	LoomArtifacts(context.Context) ([]domain.Artifact, error)
	RemoveLoom(context.Context, []domain.Artifact) ([]string, error)
	FinishLoomGC(context.Context) error
	PendingLoomGC(context.Context) (int, error)
}

type LoomGCResult struct {
	ArtifactsRemoved, Protected, Pending int
	BytesReclaimed                       int64
	Plan                                 string
}

type LoomRoots struct {
	IDs          []string
	PendingTurns map[string]bool
}

func (l *LoomStore) needsGC(bytes int64) bool {
	g := l.opts.GC
	return l.opts.Roots != nil && !g.Disabled && g.TriggerRatio > 0 && bytes > int64(float64(l.opts.MaxStoreBytes)*g.TriggerRatio)
}
func (l *LoomStore) targetBytes() int64 {
	return int64(float64(l.opts.MaxStoreBytes) * l.opts.GC.TargetRatio)
}

func (l *LoomStore) AutoGC(ctx context.Context) error {
	l.opMu.Lock()
	defer l.opMu.Unlock()
	if l.opts.GC.Disabled || l.opts.Roots == nil {
		return nil
	}
	used, err := l.rdb.TotalBytes(ctx)
	if err != nil {
		return err
	}
	if !l.needsGC(used) {
		// The previous sweep may have committed its metadata before exit.
		// Finish unlinking its files without scheduling new victims.
		store, ok := l.rdb.(loomGCStore)
		if !ok {
			return errors.New("이 저장소에서는 Loom GC를 지원하지 않습니다")
		}
		n, err := store.PendingLoomGC(ctx)
		if err != nil || n == 0 {
			return err
		}
		_, err = l.collect(ctx, l.opts.MaxStoreBytes, false, "")
		return err
	}
	_, err = l.collect(ctx, l.targetBytes(), false, "")
	return err
}

// Collect previews all eligible artifacts. Execution requires the same
// candidate set so a stale confirmation cannot delete newly eligible data.
func (l *LoomStore) Collect(ctx context.Context, dryRun bool, plan string) (LoomGCResult, error) {
	l.opMu.Lock()
	defer l.opMu.Unlock()
	if !dryRun && plan == "" {
		return LoomGCResult{}, errors.New("먼저 예상 회수량을 조회하세요")
	}
	return l.collect(ctx, 0, dryRun, plan)
}

var loomBlobKey = regexp.MustCompile(`^loom/[0-9a-f]{32}$`)

func (l *LoomStore) collect(ctx context.Context, target int64, dryRun bool, plan string) (LoomGCResult, error) {
	var result LoomGCResult
	store, ok := l.rdb.(loomGCStore)
	g := l.opts.GC
	if !ok || l.opts.Roots == nil || g.GraceHours < 1 || g.GraceHours > 8760 || !(0 < g.TargetRatio && g.TargetRatio < g.TriggerRatio && g.TriggerRatio < 1) {
		return result, errors.New("저장소의 Loom GC 설정과 참조 범위를 확인하세요")
	}
	loomFiles.Lock()
	defer loomFiles.Unlock()
	artifacts, err := store.LoomArtifacts(ctx)
	if err != nil {
		return result, err
	}
	result.Pending, err = store.PendingLoomGC(ctx)
	if err != nil {
		return result, err
	}
	snapshot := l.opts.Roots()
	roots := snapshot.IDs
	cutoff := time.Now().Add(-time.Duration(g.GraceHours) * time.Hour).UnixMilli()
	parents := make(map[string][]string)
	refs := make(map[string]int)
	var total int64
	for _, a := range artifacts {
		if !loomBlobKey.MatchString(a.BlobKey) {
			return result, errors.New("invalid Loom blob key")
		}
		if refs[a.BlobKey] == 0 {
			total += a.ByteSize
		}
		refs[a.BlobKey]++
		var meta struct {
			Parent  string
			Parents []string
			Turn    string `json:"turn_id"`
		}
		if err := json.Unmarshal([]byte(a.SourceMetaJSON), &meta); err != nil {
			return result, fmt.Errorf("loom metadata: %w", err)
		}
		parents[a.ID] = append(meta.Parents, meta.Parent)
		if a.Pinned || a.CreatedAt >= cutoff || snapshot.PendingTurns[meta.Turn] {
			roots = append(roots, a.ID)
		}
	}
	keep := make(map[string]bool)
	for len(roots) > 0 {
		i := len(roots) - 1
		id := NormalizeLoomID(roots[i])
		roots = roots[:i]
		if id == "" || keep[id] {
			continue
		}
		keep[id] = true
		roots = append(roots, parents[id]...)
	}
	var victims []domain.Artifact
	hash := sha256.New()
	_, _ = fmt.Fprintln(hash, result.Pending)
	for _, a := range artifacts {
		if keep[a.ID] {
			result.Protected++
			continue
		}
		if total-result.BytesReclaimed <= target && target > 0 {
			continue
		}
		victims = append(victims, a)
		_, _ = fmt.Fprintf(hash, "%s:%s:%d:%d\n", a.ID, a.BlobKey, a.ByteSize, a.CreatedAt)
		refs[a.BlobKey]--
		if refs[a.BlobKey] == 0 {
			result.BytesReclaimed += a.ByteSize
		}
	}
	result.ArtifactsRemoved = len(victims)
	result.Plan = hex.EncodeToString(hash.Sum(nil))
	if dryRun {
		return result, nil
	}
	if plan != "" && plan != result.Plan {
		return LoomGCResult{}, errors.New("정리 대상이 변경되었습니다. 예상 회수량을 다시 조회하세요")
	}
	keys, err := store.RemoveLoom(ctx, victims)
	if err != nil {
		return LoomGCResult{}, err
	}
	for _, key := range keys {
		if !loomBlobKey.MatchString(key) {
			return LoomGCResult{}, errors.New("invalid pending Loom key")
		}
		if err := l.blob.Delete(ctx, key); err != nil && !errors.Is(err, storage.ErrNotFound) {
			return LoomGCResult{}, fmt.Errorf("일부 Loom 파일을 다음 정리 때 다시 삭제합니다 (%w)", err)
		}
	}
	if len(keys) > 0 {
		err = store.FinishLoomGC(ctx)
	}
	return result, err
}
