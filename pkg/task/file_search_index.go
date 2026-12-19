package task

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	gg "github.com/ironpark/ggrep"
)

const (
	maxSearchRepos = 8
	maxSearchCache = 256 << 20
)

// The index is an optional accelerator. Keep only recent cold roots in memory.
// Close each mapping after copying the candidates so eviction also works on Windows.
type searchIndexCache struct {
	mu     sync.Mutex
	recent []string
}

func (c *searchIndexCache) candidates(ctx context.Context, guard *pathGuard, dir, pattern string, opts []gg.Option) ([]string, bool) {
	// ggrep builds and refreshes via OS paths, outside our FS wrapper. Only
	// index an explicitly searched, unrestricted Git root disjoint from Q data.
	if guard.dataDir == "" || len(guard.allowedRoots) != 0 || pathContains(dir, guard.dataDir) || pathContains(guard.dataDir, dir) {
		return nil, false
	}
	git, err := os.Lstat(filepath.Join(dir, ".git"))
	if err != nil || (!git.IsDir() && !git.Mode().IsRegular()) || !c.mu.TryLock() {
		return nil, false
	}
	defer c.mu.Unlock()

	base := filepath.Join(guard.dataDir, "index", "file-search-v1")
	digest := sha256.Sum256([]byte(dir))
	key := hex.EncodeToString(digest[:])
	cacheDir := filepath.Join(base, key)
	info, err := os.Lstat(cacheDir)
	if os.IsNotExist(err) {
		// One-off searches should never pay for building an index.
		if !slices.Contains(c.recent, dir) {
			c.recent = append(c.recent, dir)
			if len(c.recent) > maxSearchRepos {
				c.recent = c.recent[1:]
			}
			return nil, false
		}
		if os.MkdirAll(cacheDir, 0700) != nil {
			return nil, false
		}
	} else if err != nil || !info.IsDir() {
		return nil, false
	}

	idx, err := gg.OpenIndex(ctx, dir, gg.WithIndexCacheDir(cacheDir),
		gg.WithIndexScope(gg.IndexScope{NoIgnoreGlobal: true, NoIgnoreParent: true, NoRequireGit: true}),
		gg.WithMaxIndexFileSize(searchMaxFile), gg.WithRefreshMode(gg.RefreshStrict))
	if err != nil {
		return nil, false
	}
	paths, pruned, err := idx.Candidates(ctx, pattern, opts...)
	stats := idx.Stats()
	idx.Close()
	now := time.Now()
	_ = os.Chtimes(cacheDir, now, now)
	trimSearchCache(base, maxSearchRepos, maxSearchCache)
	if err != nil || !pruned || len(paths) > stats.FileCount/2 {
		return nil, false
	}
	return paths, true
}

func pathContains(parent, child string) bool {
	rel, err := filepath.Rel(parent, child)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// Only remove our own hash-named cache directories. Never follow a link out
// of the cache, or delete a repository when a cache entry expires.
func trimSearchCache(base string, maxCount int, maxBytes int64) {
	root, err := os.OpenRoot(base)
	if err != nil {
		return
	}
	defer root.Close()
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return
	}
	var dirs []fs.FileInfo
	for _, e := range entries {
		if !e.IsDir() || len(e.Name()) != sha256.Size*2 {
			continue
		}
		if _, err := hex.DecodeString(e.Name()); err != nil {
			continue
		}
		if info, err := e.Info(); err == nil {
			dirs = append(dirs, info)
		}
	}
	slices.SortFunc(dirs, func(a, b fs.FileInfo) int { return b.ModTime().Compare(a.ModTime()) })
	for _, d := range dirs {
		var size int64
		err := fs.WalkDir(root.FS(), d.Name(), func(_ string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() {
				return err
			}
			info, err := entry.Info()
			if err == nil {
				size += info.Size()
			}
			return err
		})
		if err != nil {
			continue
		}
		if maxCount <= 0 || size > maxBytes {
			_ = root.RemoveAll(d.Name())
			continue
		}
		maxCount--
		maxBytes -= size
	}
}
