package qignore

import (
	"io"
	"os"
	"path/filepath"
)

// Discovery rules apply to listing and searching, not access permissions.
type Workspace struct {
	root    string
	matcher Matcher
}

func Load(root string) Workspace {
	var w Workspace
	if root == "" {
		return w
	}
	r, err := os.OpenRoot(root)
	if err != nil {
		return w
	}
	defer func() { _ = r.Close() }()
	info, err := r.Lstat(".qignore")
	if err != nil || !info.Mode().IsRegular() {
		return w
	}
	file, err := r.Open(".qignore")
	if err != nil {
		return w
	}
	defer func() { _ = file.Close() }()
	b, err := io.ReadAll(io.LimitReader(file, 128<<10))
	if err != nil {
		return w
	}
	return Workspace{root, Parse(string(b))}
}
func (w Workspace) Ignored(full string, dir bool) bool {
	if w.root == "" {
		return false
	}
	rel, err := filepath.Rel(w.root, full)
	if err != nil || !filepath.IsLocal(rel) {
		return false
	}
	for rel != "." {
		if w.matcher.Matches(rel, dir) {
			return true
		}
		rel = filepath.Dir(rel)
		dir = true
	}
	return false
}
