package task

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"unicode/utf8"

	gg "github.com/ironpark/ggrep"
	"github.com/snowmerak/q/v3/pkg/domain"
)

const (
	searchMaxFile   = 2 << 20
	searchMaxOutput = 15 << 10
	searchMaxPaths  = 100000
)

type fileSearchArgs struct {
	Pattern    string
	Path       string
	Regex      bool
	IgnoreCase bool `json:"ignore_case"`
	Glob       string
	Context    int
	Limit      int
}

func registerFileSearch(r *Registry) {
	cache := new(searchIndexCache)
	r.register(ToolSpec{
		Name: "search_files", Source: domain.ToolSourceBuiltin, Risk: RiskRead,
		Description: "Search UTF-8 file contents recursively without running a shell. Use for code and project text. Returns relative paths and read_file LINE#HASH anchors. Directory walks skip hidden, ignored, binary and oversized (>2 MiB) files.",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"pattern":     map[string]any{"type": "string", "description": "Single-line literal by default."},
				"path":        map[string]any{"type": "string", "description": "Directory or file. Defaults to the room working directory."},
				"regex":       map[string]any{"type": "boolean", "description": "Interpret pattern as a regular expression."},
				"ignore_case": map[string]any{"type": "boolean"},
				"glob":        map[string]any{"type": "string", "description": "Optional filename glob such as *.go, or slash-separated relative pattern such as pkg/*/*.go."},
				"context":     map[string]any{"type": "integer", "minimum": 0, "maximum": 5, "description": "Lines before and after each matching line."},
				"limit":       map[string]any{"type": "integer", "minimum": 1, "maximum": 200, "description": "Maximum matching lines, default 50."},
			},
			"required": []string{"pattern"},
		},
		Handler: func(ctx context.Context, call CallContext, raw string) (ToolOutput, error) {
			args := fileSearchArgs{Limit: 50}
			if err := json.Unmarshal([]byte(raw), &args); err != nil {
				return ToolOutput{}, fmt.Errorf("invalid search arguments: %w", err)
			}
			text, err := args.run(ctx, call, cache)
			return ToolOutput{Content: text}, err
		},
	})
}

// ValidateFileSearch checks the query without opening any files or search indexes.
func ValidateFileSearch(raw string) error {
	a := fileSearchArgs{Limit: 50}
	if err := json.Unmarshal([]byte(raw), &a); err != nil {
		return err
	}
	_, _, err := a.compile()
	return err
}

func (a *fileSearchArgs) compile() (*gg.Engine, []gg.Option, error) {
	if a.Pattern == "" || strings.ContainsAny(a.Pattern, "\r\n\x00") || len(a.Pattern) > 4096 {
		return nil, nil, errors.New("pattern must be a nonempty single line of at most 4096 bytes")
	}
	if a.Context < 0 || a.Context > 5 || a.Limit < 1 || a.Limit > 200 {
		return nil, nil, errors.New("context must be 0–5 and limit must be 1–200")
	}
	if strings.HasPrefix(a.Glob, "**/") && !strings.Contains(a.Glob[3:], "/") {
		a.Glob = a.Glob[3:]
	}
	if _, err := path.Match(a.Glob, ""); err != nil {
		return nil, nil, fmt.Errorf("invalid glob: %w", err)
	}
	opts := []gg.Option{gg.WithContext(a.Context), gg.WithCRLF(), gg.WithNoIgnoreGlobal(), gg.WithNoIgnoreParent(), gg.WithNoRequireGit()}
	if !a.Regex {
		opts = append(opts, gg.WithFixedStrings())
	}
	if a.IgnoreCase {
		opts = append(opts, gg.WithIgnoreCase())
	}
	engine, err := gg.Compile(a.Pattern, opts...)
	if err != nil {
		return nil, nil, fmt.Errorf("invalid search pattern: %w", err)
	}
	return engine, opts, nil
}

func (a fileSearchArgs) run(ctx context.Context, call CallContext, cache *searchIndexCache) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	engine, opts, err := a.compile()
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(a.Path) == "" {
		if strings.TrimSpace(call.WorkDir) == "" && len(call.AllowedRoots) == 0 {
			return "", errors.New("specify path when the room has no working directory")
		}
		a.Path = "."
	}
	guard, err := newPathGuard(call.AllowedRoots, call.DataDir, call.WorkDir)
	if err != nil {
		return "", err
	}
	target, err := guard.resolve(a.Path)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(target)
	if err != nil {
		return "", err
	}
	if guard.ignore.Ignored(target, info.IsDir()) {
		return "", errors.New("excluded by .qignore")
	}
	dir := target
	if !info.IsDir() {
		if !info.Mode().IsRegular() || info.Size() > searchMaxFile {
			return "", errors.New("search requires a directory or a regular file up to 2 MiB")
		}
		dir = filepath.Dir(target)
	}

	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", err
	}
	defer root.Close()
	tree := &searchTree{FS: root.FS(), root: root, guard: guard, dir: dir, ctx: ctx}

	var paths []string
	if info.IsDir() {
		var indexed bool
		paths, indexed = cache.candidates(ctx, guard, dir, a.Pattern, opts)
		if !indexed {
			err = engine.WalkFS(ctx, tree, nil, func(name string) bool {
				paths = append(paths, filepath.ToSlash(name))
				return len(paths) <= searchMaxPaths
			})
			if err != nil {
				return "", err
			}
			slices.Sort(paths)
		}
	} else {
		paths = []string{filepath.Base(target)}
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if len(paths) > searchMaxPaths {
		return "", errors.New("too many files to search, specify a narrower path")
	}
	if a.Glob != "" {
		paths = slices.DeleteFunc(paths, func(name string) bool {
			if !strings.Contains(a.Glob, "/") {
				name = path.Base(name)
			}
			ok, _ := path.Match(a.Glob, name)
			return !ok
		})
	}
	return a.scan(ctx, tree, engine, paths)
}

// Restrict traversal as well as file reads. os.Root confines relative opens,
// while the guard excludes Q's private files even when the search starts above them.
type searchTree struct {
	fs.FS
	root           *os.Root
	guard          *pathGuard
	dir            string
	ctx            context.Context
	unreadableDirs atomic.Int64
}

func (t *searchTree) allowed(name string) bool {
	return fs.ValidPath(name) && !t.guard.isProtectedInternal(filepath.Join(t.dir, filepath.FromSlash(name)))
}

func (t *searchTree) Open(name string) (fs.File, error) {
	if err := t.ctx.Err(); err != nil {
		return nil, err
	}
	if !t.allowed(name) {
		return nil, fs.ErrPermission
	}
	info, err := t.root.Lstat(filepath.FromSlash(name))
	if err != nil {
		return nil, err
	}
	if !info.IsDir() && (!info.Mode().IsRegular() || info.Size() > searchMaxFile) {
		return nil, fs.ErrPermission
	}
	return t.FS.Open(name)
}

func (t *searchTree) ReadDir(name string) ([]fs.DirEntry, error) {
	if err := t.ctx.Err(); err != nil {
		return nil, err
	}
	if !t.allowed(name) {
		return nil, fs.ErrPermission
	}
	entries, err := fs.ReadDir(t.FS, name)
	if err != nil {
		t.unreadableDirs.Add(1)
		return nil, err
	}
	return slices.DeleteFunc(entries, func(e fs.DirEntry) bool {
		return t.guard.ignore.Ignored(filepath.Join(t.dir, filepath.FromSlash(name), e.Name()), e.IsDir()) || (!e.IsDir() && !e.Type().IsRegular()) || !t.allowed(path.Join(name, e.Name()))
	}), nil
}

// Scan small sorted batches so concurrent workers cannot change which matches
// make the limit. Only the current batch can run ahead of the output budget.
func (a fileSearchArgs) scan(ctx context.Context, tree *searchTree, engine *gg.Engine, paths []string) (string, error) {
	var out strings.Builder
	count, skipped := 0, 0
	for batch := range slices.Chunk(paths, min(8, runtime.GOMAXPROCS(0))) {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		type result struct {
			hits []string
			err  error
		}
		results := make([]result, len(batch))
		var wg sync.WaitGroup
		for i, name := range batch {
			wg.Go(func() {
				results[i].hits, results[i].err = a.scanFile(tree, engine, name)
			})
		}
		wg.Wait()
		if err := ctx.Err(); err != nil {
			return "", err
		}
		for _, file := range results {
			if file.err != nil {
				skipped++
				continue
			}
			for _, hit := range file.hits {
				if count >= a.Limit || out.Len()+len(hit) > searchMaxOutput {
					fmt.Fprintf(&out, "[truncated after %d matching lines; narrow path or pattern]", count)
					return out.String(), nil
				}
				out.WriteString(hit)
				count++
			}
		}
	}
	if count == 0 {
		out.WriteString("No matches.\n")
	}
	if skipped > 0 {
		fmt.Fprintf(&out, "[%d files skipped: unreadable, binary, non-UTF-8 or too large]\n", skipped)
	}
	if n := tree.unreadableDirs.Load(); n > 0 {
		fmt.Fprintf(&out, "[%d directories could not be read]", n)
	}
	return out.String(), nil
}

func (a fileSearchArgs) scanFile(tree *searchTree, engine *gg.Engine, name string) ([]string, error) {
	f, err := tree.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, searchMaxFile+1))
	if err != nil {
		return nil, err
	}
	if len(data) > searchMaxFile || bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data) {
		return nil, errors.New("not searchable text")
	}
	var hits []string
	size := 0
	engine.SearchBytesFunc(data, func(m gg.Match) bool {
		if tree.ctx.Err() != nil {
			return false
		}
		var b strings.Builder
		fmt.Fprintf(&b, "%q\n", name)
		for _, c := range m.Before {
			writeSearchLine(&b, "  ", c.LineNumber, c.Text, 0)
		}
		writeSearchLine(&b, "> ", m.LineNumber, m.Line, m.Column)
		for _, c := range m.After {
			writeSearchLine(&b, "  ", c.LineNumber, c.Text, 0)
		}
		hits = append(hits, b.String())
		size += b.Len()
		return size <= searchMaxOutput && len(hits) <= a.Limit
	})
	return hits, nil
}

func writeSearchLine(b *strings.Builder, prefix string, n int, text string, column int) {
	text = strings.TrimSuffix(text, "\r")
	hash := lineHash(text, n)
	if len(text) > 900 {
		// Keep the first match visible and hash the full line for read_file parity.
		start := min(max(column-1-200, 0), len(text)-900)
		for start > 0 && !utf8.RuneStart(text[start]) {
			start--
		}
		end := start + 900
		for end < len(text) && !utf8.RuneStart(text[end]) {
			end--
		}
		text = text[start:end]
		if start > 0 {
			text = "…" + text
		}
		text += " [line truncated]"
	}
	fmt.Fprintf(b, "%s%d#%s:%s\n", prefix, n, hash, text)
}
