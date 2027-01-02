package task

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// This guard validates the shell's starting directory only. It does not
// inspect paths embedded in the command or sandbox the spawned process.
type pathGuard struct {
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
	return &pathGuard{allowedRoots: roots, dataDir: cleanDataDir, workDir: cleanWorkDir}, nil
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
