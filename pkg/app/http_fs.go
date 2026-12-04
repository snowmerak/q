package app

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	goruntime "runtime"
	"slices"
	"strings"
)

const maxDirectoryEntries = 1000

type fsRootItem struct {
	Label string `json:"label"`
	Path  string `json:"path"`
}

type fsBreadcrumb struct {
	Label string `json:"label"`
	Path  string `json:"path"`
}

type fsDirEntry struct {
	Name   string `json:"name"`
	Path   string `json:"path"`
	Hidden bool   `json:"hidden"`
}

type fsListDirectoriesResponse struct {
	CurrentPath              string         `json:"current_path"`
	ParentPath               string         `json:"parent_path,omitempty"`
	Separator                string         `json:"separator"`
	RestrictedToAllowedRoots bool           `json:"restricted_to_allowed_roots"`
	Roots                    []fsRootItem   `json:"roots"`
	Breadcrumbs              []fsBreadcrumb `json:"breadcrumbs"`
	Entries                  []fsDirEntry   `json:"entries"`
	Truncated                bool           `json:"truncated"`
}

func (a *App) handleListDirectories(w http.ResponseWriter, r *http.Request) {
	rawPath := strings.TrimSpace(r.URL.Query().Get("path"))
	showHiddenRaw := strings.TrimSpace(r.URL.Query().Get("show_hidden"))
	showHidden := showHiddenRaw == "true" || showHiddenRaw == "1"

	cfg := a.currentConfig()
	rawAllowed := cfg.Tools.AllowedRoots
	restricted := len(rawAllowed) > 0
	allowedRoots := normalizeAllowedRoots(rawAllowed)
	lexicalAllowedRoots := cleanAllowedRootsLexical(rawAllowed)
	if restricted && len(allowedRoots) == 0 {
		writeError(w, http.StatusForbidden, "forbidden", "configured allowed_roots contains no valid directories", false, nil)
		return
	}
	cleanDataDir := normalizeDirPath(a.dataDir)

	var candidate string
	if rawPath == "" {
		if restricted {
			for _, root := range allowedRoots {
				if info, err := os.Stat(root); err == nil && info.IsDir() {
					candidate = root
					break
				}
			}
			if candidate == "" {
				writeError(w, http.StatusNotFound, "not_found", "no configured allowed_roots directory exists", false, nil)
				return
			}
		} else {
			candidate = defaultBrowseBaseDir(nil)
			if candidate == "" {
				for _, root := range listSystemRoots() {
					if info, err := os.Stat(root); err == nil && info.IsDir() {
						candidate = root
						break
					}
				}
			}
			if candidate == "" {
				writeError(w, http.StatusNotFound, "not_found", "no default directory available", false, nil)
				return
			}
		}
	} else {
		expanded := expandUserHome(rawPath)
		if !filepath.IsAbs(expanded) {
			if base := defaultBrowseBaseDir(allowedRoots); base != "" {
				expanded = filepath.Join(base, expanded)
			}
		}
		abs, err := filepath.Abs(expanded)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_input", "invalid directory path", false, nil)
			return
		}
		candidate = filepath.Clean(abs)
	}

	resolved, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		// Reject out-of-root paths before exposing whether they exist on disk.
		if restricted {
			_, inEval := matchingAllowedRoot(allowedRoots, candidate)
			_, inLexical := matchingAllowedRoot(lexicalAllowedRoots, candidate)
			if !inEval && !inLexical {
				writeError(w, http.StatusForbidden, "forbidden", "path escapes configured allowed_roots", false, nil)
				return
			}
		}
		if isProtectedQInternal(cleanDataDir, candidate) {
			writeError(w, http.StatusForbidden, "forbidden", "access to protected q internal storage is denied", false, nil)
			return
		}
		switch {
		case errors.Is(err, os.ErrNotExist):
			writeError(w, http.StatusNotFound, "not_found", "directory not found", false, nil)
		case errors.Is(err, os.ErrPermission):
			writeError(w, http.StatusForbidden, "forbidden", "permission denied for directory", false, nil)
		default:
			writeError(w, http.StatusInternalServerError, "internal", err.Error(), true, nil)
		}
		return
	}
	resolved = filepath.Clean(resolved)

	if restricted {
		if _, ok := matchingAllowedRoot(allowedRoots, resolved); !ok {
			writeError(w, http.StatusForbidden, "forbidden", "path escapes configured allowed_roots", false, nil)
			return
		}
	}
	if isProtectedQInternal(cleanDataDir, resolved) {
		writeError(w, http.StatusForbidden, "forbidden", "access to protected q internal storage is denied", false, nil)
		return
	}

	dirHandle, err := os.Open(resolved)
	if err != nil {
		switch {
		case errors.Is(err, os.ErrNotExist):
			writeError(w, http.StatusNotFound, "not_found", "directory not found", false, nil)
		case errors.Is(err, os.ErrPermission):
			writeError(w, http.StatusForbidden, "forbidden", "permission denied reading directory", false, nil)
		default:
			writeError(w, http.StatusInternalServerError, "internal", err.Error(), true, nil)
		}
		return
	}
	defer func() { _ = dirHandle.Close() }()

	info, err := dirHandle.Stat()
	if err != nil {
		if errors.Is(err, os.ErrPermission) {
			writeError(w, http.StatusForbidden, "forbidden", "permission denied for directory", false, nil)
			return
		}
		writeError(w, http.StatusInternalServerError, "internal", err.Error(), true, nil)
		return
	}
	if !info.IsDir() {
		writeError(w, http.StatusBadRequest, "invalid_input", "path is not a directory", false, nil)
		return
	}

	dirEntries, err := dirHandle.ReadDir(-1)
	if err != nil {
		if errors.Is(err, os.ErrPermission) {
			writeError(w, http.StatusForbidden, "forbidden", "permission denied reading directory", false, nil)
			return
		}
		writeError(w, http.StatusInternalServerError, "internal", err.Error(), true, nil)
		return
	}

	entries := make([]fsDirEntry, 0, len(dirEntries))
	for _, entry := range dirEntries {
		name := entry.Name()
		hidden := strings.HasPrefix(name, ".")
		if hidden && !showHidden {
			continue
		}
		childPath := filepath.Join(resolved, name)
		if !entry.IsDir() {
			if entry.Type()&os.ModeSymlink == 0 {
				continue
			}
			childInfo, err := os.Stat(childPath)
			if err != nil || !childInfo.IsDir() {
				continue
			}
		}
		childResolved, err := filepath.EvalSymlinks(childPath)
		if err != nil {
			continue
		}
		childResolved = filepath.Clean(childResolved)
		if restricted {
			if _, ok := matchingAllowedRoot(allowedRoots, childResolved); !ok {
				continue
			}
		}
		if isProtectedQInternal(cleanDataDir, childResolved) {
			continue
		}
		entries = append(entries, fsDirEntry{
			Name:   name,
			Path:   filepath.Clean(childPath),
			Hidden: hidden,
		})
	}

	slices.SortFunc(entries, func(a, b fsDirEntry) int {
		la := strings.ToLower(a.Name)
		lb := strings.ToLower(b.Name)
		if la < lb {
			return -1
		}
		if la > lb {
			return 1
		}
		if a.Name < b.Name {
			return -1
		}
		if a.Name > b.Name {
			return 1
		}
		return 0
	})

	truncated := false
	if len(entries) > maxDirectoryEntries {
		entries = entries[:maxDirectoryEntries]
		truncated = true
	}

	parentPath := filepath.Dir(resolved)
	if parentPath == resolved {
		parentPath = ""
	} else {
		parentResolved, err := filepath.EvalSymlinks(parentPath)
		if err == nil {
			parentResolved = filepath.Clean(parentResolved)
		} else {
			parentResolved = filepath.Clean(parentPath)
		}
		if restricted {
			if _, ok := matchingAllowedRoot(allowedRoots, parentResolved); !ok {
				parentPath = ""
			}
		}
		if parentPath != "" && isProtectedQInternal(cleanDataDir, parentResolved) {
			parentPath = ""
		}
	}

	roots := buildBrowseRoots(allowedRoots, cleanDataDir)
	breadcrumbs := buildDirectoryBreadcrumbs(resolved, allowedRoots, restricted)

	writeJSON(w, http.StatusOK, fsListDirectoriesResponse{
		CurrentPath:              resolved,
		ParentPath:               parentPath,
		Separator:                string(os.PathSeparator),
		RestrictedToAllowedRoots: restricted,
		Roots:                    roots,
		Breadcrumbs:              breadcrumbs,
		Entries:                  entries,
		Truncated:                truncated,
	})
}

func expandUserHome(raw string) string {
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

func normalizeDirPath(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	abs, err := filepath.Abs(expandUserHome(trimmed))
	if err != nil {
		return filepath.Clean(trimmed)
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		abs = resolved
	}
	return filepath.Clean(abs)
}

func cleanAllowedRootsLexical(raw []string) []string {
	roots := make([]string, 0, len(raw))
	seen := make(map[string]struct{}, len(raw))
	for _, r := range raw {
		trimmed := strings.TrimSpace(r)
		if trimmed == "" {
			continue
		}
		abs, err := filepath.Abs(expandUserHome(trimmed))
		if err != nil {
			continue
		}
		clean := filepath.Clean(abs)
		if _, dup := seen[clean]; dup {
			continue
		}
		seen[clean] = struct{}{}
		roots = append(roots, clean)
	}
	return roots
}

func normalizeAllowedRoots(raw []string) []string {
	roots := make([]string, 0, len(raw))
	seen := make(map[string]struct{}, len(raw))
	for _, r := range raw {
		norm := normalizeDirPath(r)
		if norm == "" {
			continue
		}
		if _, dup := seen[norm]; dup {
			continue
		}
		seen[norm] = struct{}{}
		roots = append(roots, norm)
	}
	return roots
}

func defaultBrowseBaseDir(allowedRoots []string) string {
	for _, root := range allowedRoots {
		if info, err := os.Stat(root); err == nil && info.IsDir() {
			return root
		}
	}
	if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
		return normalizeDirPath(home)
	}
	if wd, err := os.Getwd(); err == nil && strings.TrimSpace(wd) != "" {
		return normalizeDirPath(wd)
	}
	return ""
}

func isPathWithin(root, target string) bool {
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

func matchingAllowedRoot(roots []string, target string) (string, bool) {
	var best string
	for _, root := range roots {
		if isPathWithin(root, target) && len(root) > len(best) {
			best = root
		}
	}
	return best, best != ""
}

func isProtectedQInternal(dataDir, target string) bool {
	if dataDir == "" {
		return false
	}
	rel, err := filepath.Rel(dataDir, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	norm := filepath.ToSlash(rel)
	if goruntime.GOOS == "windows" {
		norm = strings.ToLower(norm)
	}
	top, _, _ := strings.Cut(norm, "/")
	switch {
	case top == "index" || top == "blobs" || top == "chatgpt" || top == "browser" || top == "work-sessions" || top == "instance.lock" || top == "config.json":
		return true
	case strings.HasPrefix(top, "q.sqlite"):
		return true
	}
	return false
}

func buildBrowseRoots(allowedRoots []string, cleanDataDir string) []fsRootItem {
	if len(allowedRoots) > 0 {
		existing := make([]string, 0, len(allowedRoots))
		for _, root := range allowedRoots {
			if info, err := os.Stat(root); err != nil || !info.IsDir() {
				continue
			}
			if isProtectedQInternal(cleanDataDir, root) {
				continue
			}
			existing = append(existing, root)
		}
		baseCounts := make(map[string]int, len(existing))
		for _, p := range existing {
			baseCounts[filepath.Base(p)]++
		}
		out := make([]fsRootItem, 0, len(existing))
		for _, p := range existing {
			base := filepath.Base(p)
			label := base
			if base == "" || base == "." || base == string(os.PathSeparator) || filepath.Dir(p) == p || baseCounts[base] > 1 {
				label = p
			}
			out = append(out, fsRootItem{Label: label, Path: p})
		}
		return out
	}

	out := make([]fsRootItem, 0, 4)
	seen := make(map[string]struct{})
	addExisting := func(label, raw string) {
		norm := normalizeDirPath(raw)
		if norm == "" {
			return
		}
		if _, dup := seen[norm]; dup {
			return
		}
		if info, err := os.Stat(norm); err != nil || !info.IsDir() {
			return
		}
		seen[norm] = struct{}{}
		out = append(out, fsRootItem{Label: label, Path: norm})
	}

	if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
		addExisting("Home", home)
	}
	if wd, err := os.Getwd(); err == nil && strings.TrimSpace(wd) != "" {
		addExisting("Current", wd)
	}
	for _, sysRoot := range listSystemRoots() {
		clean := filepath.Clean(sysRoot)
		if clean == "" {
			continue
		}
		if _, dup := seen[clean]; dup {
			continue
		}
		seen[clean] = struct{}{}
		out = append(out, fsRootItem{Label: clean, Path: clean})
	}
	return out
}

func buildDirectoryBreadcrumbs(target string, allowedRoots []string, restricted bool) []fsBreadcrumb {
	reversed := make([]fsBreadcrumb, 0, 8)
	cur := filepath.Clean(target)
	for {
		label := filepath.Base(cur)
		parent := filepath.Dir(cur)
		isFSRoot := parent == cur
		if isFSRoot || label == "" || label == "." || label == string(os.PathSeparator) {
			label = cur
		}
		reversed = append(reversed, fsBreadcrumb{
			Label: label,
			Path:  cur,
		})
		if isFSRoot {
			break
		}
		if restricted {
			if _, ok := matchingAllowedRoot(allowedRoots, parent); !ok {
				// Current node is the top-most accessible allowed root.
				reversed[len(reversed)-1].Label = cur
				break
			}
		}
		cur = parent
	}
	slices.Reverse(reversed)
	return reversed
}
