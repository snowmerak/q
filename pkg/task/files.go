package task

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/snowmerak/q/v3/internal/qignore"
	"hash/fnv"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/snowmerak/q/v3/internal/fsutil"
	"github.com/snowmerak/q/v3/pkg/domain"
)

const lineAnchorAlphabet = "ZPMQVRWSNKTXJBYH"

// Models sometimes copy the whole read_file line. Only the leading
// line number and two hash characters identify the anchor.
var lineAnchorRE = regexp.MustCompile(`^(\d+)#([` + lineAnchorAlphabet + `]{2})`)

func lineHash(content string, lineNum int) string {
	h := fnv.New32a()
	_, _ = fmt.Fprintf(h, "%d:%s", lineNum, content)
	sum := h.Sum32()
	return string([]byte{lineAnchorAlphabet[sum%16], lineAnchorAlphabet[(sum/16)%16]})
}

// FormatLineAnchors uses the same line numbering for files and response drafts.
func FormatLineAnchors(lines []string, startLine int) string {
	var b strings.Builder
	for i, line := range lines {
		if i > 0 {
			b.WriteByte('\n')
		}
		n := startLine + i
		fmt.Fprintf(&b, "%d#%s:%s", n, lineHash(line, n), line)
	}
	return b.String()
}

type pathGuard struct {
	ignore       qignore.Workspace
	allowedRoots []string
	dataDir      string
	workDir      string
}

func expandUserPath(raw string) string {
	if raw == "~" || strings.HasPrefix(raw, "~/") || strings.HasPrefix(raw, `~\`) {
		if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
			if raw == "~" {
				return home
			}
			return filepath.Join(home, raw[2:])
		}
	}
	return raw
}

func newPathGuard(allowedRoots []string, dataDir, workDir string) (*pathGuard, error) {
	roots := make([]string, 0, len(allowedRoots))
	for _, r := range allowedRoots {
		r = strings.TrimSpace(r)
		if r == "" {
			continue
		}
		abs, err := filepath.Abs(expandUserPath(r))
		if err != nil {
			continue
		}
		if resolved, err := filepath.EvalSymlinks(abs); err == nil {
			abs = resolved
		}
		roots = append(roots, filepath.Clean(abs))
	}
	var cleanDataDir string
	if strings.TrimSpace(dataDir) != "" {
		if abs, err := filepath.Abs(dataDir); err == nil {
			if resolved, err := filepath.EvalSymlinks(abs); err == nil {
				abs = resolved
			}
			cleanDataDir = filepath.Clean(abs)
		}
	}
	var cleanWorkDir string
	if trimmed := strings.TrimSpace(workDir); trimmed != "" {
		if abs, err := filepath.Abs(expandUserPath(trimmed)); err == nil {
			if resolved, err := evalSymlinksWithMissingTail(abs); err == nil {
				abs = resolved
			}
			cleanWorkDir = filepath.Clean(abs)
		}
	}
	return &pathGuard{ignore: qignore.Load(cleanWorkDir), allowedRoots: roots, dataDir: cleanDataDir, workDir: cleanWorkDir}, nil
}

func (g *pathGuard) defaultBaseDir() string {
	if g.workDir != "" {
		return g.workDir
	}
	if len(g.allowedRoots) > 0 {
		return g.allowedRoots[0]
	}
	if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
		return filepath.Clean(home)
	}
	if wd, err := os.Getwd(); err == nil && strings.TrimSpace(wd) != "" {
		return filepath.Clean(wd)
	}
	return ""
}

// resolve validates rawPath against optional allowed_roots (or allows full system
// access when allowed_roots is empty) while always rejecting protected Q data-dir internals.
func (g *pathGuard) resolve(rawPath string) (string, error) {
	rawPath = strings.TrimSpace(rawPath)
	if rawPath == "" {
		return "", errors.New("path is required")
	}
	candidate := expandUserPath(rawPath)
	if !filepath.IsAbs(candidate) {
		if base := g.defaultBaseDir(); base != "" {
			candidate = filepath.Join(base, candidate)
		}
	}
	abs, err := filepath.Abs(candidate)
	if err != nil {
		return "", err
	}
	abs = filepath.Clean(abs)
	if len(g.allowedRoots) > 0 && !g.withinAllowed(abs) {
		return "", fmt.Errorf("path %q escapes configured allowed_roots", rawPath)
	}

	resolved, err := evalSymlinksWithMissingTail(abs)
	if err != nil {
		return "", err
	}
	if len(g.allowedRoots) > 0 && !g.withinAllowed(resolved) {
		return "", fmt.Errorf("symlink %q escapes configured allowed_roots", rawPath)
	}
	if g.isProtectedInternal(resolved) {
		return "", fmt.Errorf("access to protected q internal storage %q is denied", rawPath)
	}
	return resolved, nil
}

func (g *pathGuard) withinAllowed(target string) bool {
	for _, root := range g.allowedRoots {
		rel, err := filepath.Rel(root, target)
		if err != nil {
			continue
		}
		if rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))) {
			return true
		}
	}
	return false
}

func (g *pathGuard) isProtectedInternal(target string) bool {
	if g.dataDir == "" {
		return false
	}
	rel, err := filepath.Rel(g.dataDir, target)
	return err == nil && (rel == "." || filepath.IsLocal(rel))
}

func evalSymlinksWithMissingTail(abs string) (string, error) {
	cur := abs
	var tail []string
	for {
		resolved, err := filepath.EvalSymlinks(cur)
		if err == nil {
			out := resolved
			for i := len(tail) - 1; i >= 0; i-- {
				out = filepath.Join(out, tail[i])
			}
			return filepath.Clean(out), nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return filepath.Clean(abs), nil
		}
		tail = append(tail, filepath.Base(cur))
		cur = parent
	}
}

func registerFileTools(r *Registry) {
	registerFileSearch(r)
	guardFor := func(call CallContext) (*pathGuard, error) {
		return newPathGuard(call.AllowedRoots, call.DataDir, call.WorkDir)
	}

	r.register(ToolSpec{
		Name:        "read_file",
		Description: "Read UTF-8 text file lines formatted with LINE#HASH anchors for safe edit_file anchoring.",
		Source:      domain.ToolSourceBuiltin,
		Risk:        RiskRead,
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path":       map[string]any{"type": "string"},
				"start_line": map[string]any{"type": "integer", "description": "1-based start line (default 1)"},
				"end_line":   map[string]any{"type": "integer", "description": "1-based inclusive end line"},
			},
			"required": []string{"path"},
		},
		Handler: func(_ context.Context, call CallContext, argsJSON string) (ToolOutput, error) {
			guard, err := guardFor(call)
			if err != nil {
				return ToolOutput{Content: err.Error(), IsError: true}, nil
			}
			var args struct {
				Path      string `json:"path"`
				StartLine int    `json:"start_line"`
				EndLine   int    `json:"end_line"`
			}
			if err := json.Unmarshal([]byte(argsJSON), &args); err != nil {
				return ToolOutput{Content: "invalid args: " + err.Error(), IsError: true}, nil
			}
			target, err := guard.resolve(args.Path)
			if err != nil {
				return ToolOutput{Content: err.Error(), IsError: true}, nil
			}
			data, err := os.ReadFile(target)
			if err != nil {
				return ToolOutput{Content: err.Error(), IsError: true}, nil
			}
			lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
			start := max(1, args.StartLine)
			if start > len(lines) {
				return ToolOutput{Content: fmt.Sprintf("start_line %d exceeds file length %d", start, len(lines)), IsError: true}, nil
			}
			end := args.EndLine
			if end <= 0 || end > len(lines) {
				end = len(lines)
			}
			if end < start {
				return ToolOutput{Content: "end_line < start_line", IsError: true}, nil
			}
			return ToolOutput{Content: FormatLineAnchors(lines[start-1:end], start), File: &FileObservation{Target: target, Content: sha256.Sum256(data)}}, nil
		},
	})

	r.register(ToolSpec{
		Name:        "edit_file",
		Description: "Atomically replace lines from start_anchor through end_anchor. Use LINE#HASH from read_file. Text after the two hash characters is ignored in both anchors.",
		Source:      domain.ToolSourceBuiltin,
		Risk:        RiskWrite,
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path":         map[string]any{"type": "string"},
				"start_anchor": map[string]any{"type": "string", "description": "LINE#HASH anchor of first line to replace"},
				"end_anchor":   map[string]any{"type": "string", "description": "Optional LINE#HASH anchor of last line to replace (defaults to start_anchor)"},
				"new_content":  map[string]any{"type": "string"},
			},
			"required": []string{"path", "start_anchor", "new_content"},
		},
		Handler: func(_ context.Context, call CallContext, argsJSON string) (ToolOutput, error) {
			guard, err := guardFor(call)
			if err != nil {
				return ToolOutput{Content: err.Error(), IsError: true}, nil
			}
			var args struct {
				Path        string  `json:"path"`
				StartAnchor string  `json:"start_anchor"`
				EndAnchor   string  `json:"end_anchor"`
				NewContent  *string `json:"new_content"`
			}
			if err := json.Unmarshal([]byte(argsJSON), &args); err != nil {
				return ToolOutput{Content: "invalid args: " + err.Error(), IsError: true}, nil
			}
			if args.NewContent == nil {
				return ToolOutput{Content: "new_content is required. Supply an explicit empty string to clear the selected lines", IsError: true}, nil
			}
			startLine, startHash, endLine, endHash, err := ParseEditAnchors(args.StartAnchor, args.EndAnchor)
			if err != nil {
				return ToolOutput{Content: err.Error(), IsError: true}, nil
			}
			target, err := guard.resolve(args.Path)
			if err != nil {
				return ToolOutput{Content: err.Error(), IsError: true}, nil
			}
			data, err := os.ReadFile(target)
			if err != nil {
				return ToolOutput{Content: err.Error(), IsError: true}, nil
			}
			lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
			if err := checkAnchors(lines, startLine, startHash, endLine, endHash, "file"); err != nil {
				return ToolOutput{Content: err.Error(), IsError: true}, nil
			}

			replacementLines := strings.Split(strings.ReplaceAll(*args.NewContent, "\r\n", "\n"), "\n")
			merged := make([]string, 0, len(lines)-(endLine-startLine+1)+len(replacementLines))
			merged = append(merged, lines[:startLine-1]...)
			merged = append(merged, replacementLines...)
			merged = append(merged, lines[endLine:]...)
			if slices.Equal(merged, lines) {
				return ToolOutput{Content: "No content change. The selected lines already match. Verify the target before editing again.", File: &FileObservation{Target: target, Content: sha256.Sum256(data), Unchanged: true}}, nil
			}
			updated := []byte(strings.Join(merged, "\n"))
			if err := fsutil.WriteFileAtomic(target, updated, 0o644); err != nil {
				return ToolOutput{Content: err.Error(), IsError: true}, nil
			}
			return ToolOutput{Content: fmt.Sprintf("Edited %s lines %d..%d (%d replacement lines).", args.Path, startLine, endLine, len(replacementLines)), File: &FileObservation{Target: target, Content: sha256.Sum256(updated)}}, nil
		},
	})

	r.register(ToolSpec{
		Name:        "write_file",
		Description: "Atomically create or overwrite a file (restricted to allowed_roots only if configured).",
		Source:      domain.ToolSourceBuiltin,
		Risk:        RiskWrite,
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path":    map[string]any{"type": "string"},
				"content": map[string]any{"type": "string"},
			},
			"required": []string{"path", "content"},
		},
		Handler: func(_ context.Context, call CallContext, argsJSON string) (ToolOutput, error) {
			guard, err := guardFor(call)
			if err != nil {
				return ToolOutput{Content: err.Error(), IsError: true}, nil
			}
			var args struct {
				Path    string  `json:"path"`
				Content *string `json:"content"`
			}
			if err := json.Unmarshal([]byte(argsJSON), &args); err != nil {
				return ToolOutput{Content: "invalid args: " + err.Error(), IsError: true}, nil
			}
			target, err := guard.resolve(args.Path)
			if err != nil {
				return ToolOutput{Content: err.Error(), IsError: true}, nil
			}
			if args.Content == nil {
				return ToolOutput{Content: "content is required. Supply an explicit empty string to write an empty file", IsError: true}, nil
			}
			if err := fsutil.WriteFileAtomic(target, []byte(*args.Content), 0o644); err != nil {
				return ToolOutput{Content: err.Error(), IsError: true}, nil
			}
			return ToolOutput{Content: fmt.Sprintf("Wrote %d bytes to %s.", len(*args.Content), args.Path), File: &FileObservation{Target: target, Content: sha256.Sum256([]byte(*args.Content))}}, nil
		},
	})

	r.register(ToolSpec{
		Name:        "list_directory",
		Description: "List entries inside a directory within allowed roots. A successful empty listing confirms read access. Respect ignore rules and avoid repeating the check via shell.",
		Source:      domain.ToolSourceBuiltin,
		Risk:        RiskRead,
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path": map[string]any{"type": "string"},
			},
			"required": []string{"path"},
		},
		Handler: func(_ context.Context, call CallContext, argsJSON string) (ToolOutput, error) {
			guard, err := guardFor(call)
			if err != nil {
				return ToolOutput{Content: err.Error(), IsError: true}, nil
			}
			var args struct {
				Path string `json:"path"`
			}
			if err := json.Unmarshal([]byte(argsJSON), &args); err != nil {
				return ToolOutput{Content: "invalid args: " + err.Error(), IsError: true}, nil
			}
			target, err := guard.resolve(args.Path)
			if err != nil {
				return ToolOutput{Content: err.Error(), IsError: true}, nil
			}
			entries, err := os.ReadDir(target)
			if err != nil {
				return ToolOutput{Content: err.Error(), IsError: true}, nil
			}
			if len(entries) == 0 {
				return ToolOutput{Content: "Directory read succeeded. Directory is empty."}, nil
			}
			sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
			var b strings.Builder
			for _, e := range entries {
				if guard.ignore.Ignored(filepath.Join(target, e.Name()), e.IsDir()) {
					continue
				}
				kind := "file"
				if e.IsDir() {
					kind = "dir"
				}
				fmt.Fprintf(&b, "%s\t%s\n", kind, e.Name())
			}
			if b.Len() == 0 {
				return ToolOutput{Content: "Directory read succeeded. All entries ignored."}, nil
			}
			return ToolOutput{Content: strings.TrimSpace(b.String())}, nil
		},
	})

	r.register(ToolSpec{
		Name:        "create_directory",
		Description: "Create a directory and parents (restricted to allowed_roots only if configured).",
		Source:      domain.ToolSourceBuiltin,
		Risk:        RiskWrite,
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path": map[string]any{"type": "string"},
			},
			"required": []string{"path"},
		},
		Handler: func(_ context.Context, call CallContext, argsJSON string) (ToolOutput, error) {
			guard, err := guardFor(call)
			if err != nil {
				return ToolOutput{Content: err.Error(), IsError: true}, nil
			}
			var args struct {
				Path string `json:"path"`
			}
			if err := json.Unmarshal([]byte(argsJSON), &args); err != nil {
				return ToolOutput{Content: "invalid args: " + err.Error(), IsError: true}, nil
			}
			target, err := guard.resolve(args.Path)
			if err != nil {
				return ToolOutput{Content: err.Error(), IsError: true}, nil
			}
			if err := os.MkdirAll(target, 0o755); err != nil {
				return ToolOutput{Content: err.Error(), IsError: true}, nil
			}
			return ToolOutput{Content: "Created directory " + args.Path}, nil
		},
	})

	r.register(ToolSpec{
		Name:        "move_path",
		Description: "Move or rename a file or directory (restricted to allowed_roots only if configured).",
		Source:      domain.ToolSourceBuiltin,
		Risk:        RiskWrite,
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"source":      map[string]any{"type": "string"},
				"destination": map[string]any{"type": "string"},
			},
			"required": []string{"source", "destination"},
		},
		Handler: func(_ context.Context, call CallContext, argsJSON string) (ToolOutput, error) {
			guard, err := guardFor(call)
			if err != nil {
				return ToolOutput{Content: err.Error(), IsError: true}, nil
			}
			var args struct {
				Source      string `json:"source"`
				Destination string `json:"destination"`
			}
			if err := json.Unmarshal([]byte(argsJSON), &args); err != nil {
				return ToolOutput{Content: "invalid args: " + err.Error(), IsError: true}, nil
			}
			src, err := guard.resolve(args.Source)
			if err != nil {
				return ToolOutput{Content: err.Error(), IsError: true}, nil
			}
			dst, err := guard.resolve(args.Destination)
			if err != nil {
				return ToolOutput{Content: err.Error(), IsError: true}, nil
			}
			if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
				return ToolOutput{Content: err.Error(), IsError: true}, nil
			}
			if err := os.Rename(src, dst); err != nil {
				return ToolOutput{Content: err.Error(), IsError: true}, nil
			}
			return ToolOutput{Content: fmt.Sprintf("Moved %s -> %s", args.Source, args.Destination)}, nil
		},
	})

	r.register(ToolSpec{
		Name:        "copy_path",
		Description: "Copy a file (restricted to allowed_roots only if configured).",
		Source:      domain.ToolSourceBuiltin,
		Risk:        RiskWrite,
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"source":      map[string]any{"type": "string"},
				"destination": map[string]any{"type": "string"},
			},
			"required": []string{"source", "destination"},
		},
		Handler: func(_ context.Context, call CallContext, argsJSON string) (ToolOutput, error) {
			guard, err := guardFor(call)
			if err != nil {
				return ToolOutput{Content: err.Error(), IsError: true}, nil
			}
			var args struct {
				Source      string `json:"source"`
				Destination string `json:"destination"`
			}
			if err := json.Unmarshal([]byte(argsJSON), &args); err != nil {
				return ToolOutput{Content: "invalid args: " + err.Error(), IsError: true}, nil
			}
			src, err := guard.resolve(args.Source)
			if err != nil {
				return ToolOutput{Content: err.Error(), IsError: true}, nil
			}
			dst, err := guard.resolve(args.Destination)
			if err != nil {
				return ToolOutput{Content: err.Error(), IsError: true}, nil
			}
			inF, err := os.Open(src)
			if err != nil {
				return ToolOutput{Content: err.Error(), IsError: true}, nil
			}
			defer inF.Close()
			if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
				return ToolOutput{Content: err.Error(), IsError: true}, nil
			}
			outF, err := os.Create(dst)
			if err != nil {
				return ToolOutput{Content: err.Error(), IsError: true}, nil
			}
			_, copyErr := io.Copy(outF, inF)
			closeErr := outF.Close()
			if copyErr != nil {
				return ToolOutput{Content: copyErr.Error(), IsError: true}, nil
			}
			if closeErr != nil {
				return ToolOutput{Content: closeErr.Error(), IsError: true}, nil
			}
			return ToolOutput{Content: fmt.Sprintf("Copied %s -> %s", args.Source, args.Destination)}, nil
		},
	})

	r.register(ToolSpec{
		Name:        "remove_path",
		Description: "Remove a file or directory tree (cannot remove a filesystem root or an allowed_root itself).",
		Source:      domain.ToolSourceBuiltin,
		Risk:        RiskWrite,
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"path":      map[string]any{"type": "string"},
				"recursive": map[string]any{"type": "boolean"},
			},
			"required": []string{"path"},
		},
		Handler: func(_ context.Context, call CallContext, argsJSON string) (ToolOutput, error) {
			guard, err := guardFor(call)
			if err != nil {
				return ToolOutput{Content: err.Error(), IsError: true}, nil
			}
			var args struct {
				Path      string `json:"path"`
				Recursive bool   `json:"recursive"`
			}
			if err := json.Unmarshal([]byte(argsJSON), &args); err != nil {
				return ToolOutput{Content: "invalid args: " + err.Error(), IsError: true}, nil
			}
			target, err := guard.resolve(args.Path)
			if err != nil {
				return ToolOutput{Content: err.Error(), IsError: true}, nil
			}
			if filepath.Dir(target) == target {
				return ToolOutput{Content: "refusing to remove filesystem root", IsError: true}, nil
			}
			for _, root := range guard.allowedRoots {
				if target == root {
					return ToolOutput{Content: "refusing to remove allowed_root itself", IsError: true}, nil
				}
			}
			if args.Recursive {
				err = os.RemoveAll(target)
			} else {
				err = os.Remove(target)
			}
			if err != nil {
				return ToolOutput{Content: err.Error(), IsError: true}, nil
			}
			return ToolOutput{Content: "Removed " + args.Path}, nil
		},
	})
}

func checkAnchors(lines []string, start int, startHash string, end int, endHash, source string) error {
	if end > len(lines) {
		return fmt.Errorf("anchor line %d out of range (%d lines)", end, len(lines))
	}
	if got := lineHash(lines[start-1], start); got != startHash {
		return fmt.Errorf("stale start_anchor %d#%s (current %d#%s); re-read %s", start, startHash, start, got, source)
	}
	if got := lineHash(lines[end-1], end); got != endHash {
		return fmt.Errorf("stale end_anchor %d#%s (current %d#%s); re-read %s", end, endHash, end, got, source)
	}
	return nil
}

// DraftRange verifies both endpoints against the current draft.
func DraftRange(lines []string, first, last string) (int, int, error) {
	start, a, end, b, err := ParseEditAnchors(first, last)
	if err != nil {
		return 0, 0, err
	}
	return start, end, checkAnchors(lines, start, a, end, b, "draft with response_read")
}

// ParseEditAnchors checks syntax only. Verify hashes against the file at execution.
func ParseEditAnchors(start, end string) (int, string, int, string, error) {
	if end == "" {
		end = start
	}
	startLine, startHash, ok1 := parseAnchorToken(start)
	endLine, endHash, ok2 := parseAnchorToken(end)
	if !ok1 || !ok2 || endLine < startLine {
		return 0, "", 0, "", errors.New("invalid LINE#HASH anchor(s). Use start_anchor and optional end_anchor from read_file in ascending order, e.g. 1#ZJ")
	}
	return startLine, startHash, endLine, endHash, nil
}

func parseAnchorToken(value string) (int, string, bool) {
	m := lineAnchorRE.FindStringSubmatch(strings.TrimSpace(value))
	if m == nil {
		return 0, "", false
	}
	n, err := strconv.Atoi(m[1])
	if err != nil || n < 1 {
		return 0, "", false
	}
	return n, m[2], true
}
