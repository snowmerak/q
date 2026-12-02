package app

import (
	"bytes"
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	maxChangedFiles = 200
	maxStatusBytes  = 1 << 20
	maxPatchBytes   = 128 << 10
)

type roomChangedFile struct {
	Path     string `json:"path"`
	Index    string `json:"index"`
	Worktree string `json:"worktree"`
}

type roomFilePatch struct {
	Staged    string `json:"staged"`
	Unstaged  string `json:"unstaged"`
	Truncated bool   `json:"truncated"`
}

type gitWorktree struct {
	executable string
	root       string
	roomDir    string
	dataDir    string
	settings   []string
}

func (a *App) handleRoomFileChanges(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	remote, _, err := net.SplitHostPort(r.RemoteAddr)
	host := r.Host
	if name, _, err := net.SplitHostPort(host); err == nil {
		host = name
	}
	if err != nil || !net.ParseIP(remote).IsLoopback() ||
		(!strings.EqualFold(host, "localhost") && !net.ParseIP(strings.Trim(host, "[]")).IsLoopback()) {
		writeError(w, http.StatusForbidden, "forbidden", "File Changes requires a local connection to Q.", false, nil)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	room, err := a.rdb.Rooms().Get(ctx, r.PathValue("id"))
	if err != nil {
		writeDomainError(w, err)
		return
	}
	workspace := gitWorktree{roomDir: normalizeDirPath(room.WorkDir), dataDir: normalizeDirPath(a.dataDir)}
	var state string
	switch {
	case workspace.roomDir == "":
		state = "no_work_dir"
	case !workspace.directoryAllowed(a.currentConfig().Tools.AllowedRoots):
		writeError(w, http.StatusForbidden, "forbidden", "The room working directory is outside the allowed workspace.", false, nil)
		return
	default:
		state, err = workspace.discover(ctx)
		if err != nil {
			writeRoomGitError(w, ctx)
			return
		}
	}

	files := make([]roomChangedFile, 0)
	var truncated bool
	if state == "ready" {
		files, truncated, err = workspace.changedFiles(ctx)
		if err != nil {
			writeRoomGitError(w, ctx)
			return
		}
	}
	if path := r.URL.Query().Get("path"); path != "" {
		for _, file := range files {
			if file.Path == path {
				patch, err := workspace.patch(ctx, file)
				if err != nil {
					writeRoomGitError(w, ctx)
					return
				}
				writeJSON(w, http.StatusOK, patch)
				return
			}
		}
		writeError(w, http.StatusNotFound, "not_found", "This file is no longer listed as changed. Refresh File Changes.", false, nil)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"state": state, "files": files, "truncated": truncated})
}

func writeRoomGitError(w http.ResponseWriter, ctx context.Context) {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		writeError(w, http.StatusGatewayTimeout, "timeout", "Git took too long to read the working directory.", true, nil)
		return
	}
	writeError(w, http.StatusServiceUnavailable, "unavailable", "Git could not read the room working directory.", true, nil)
}

func (g gitWorktree) directoryAllowed(rawRoots []string) bool {
	if isProtectedQInternal(g.dataDir, g.roomDir) {
		return false
	}
	if len(rawRoots) == 0 {
		return true
	}
	_, allowed := matchingAllowedRoot(normalizeAllowedRoots(rawRoots), g.roomDir)
	return allowed
}

func (g *gitWorktree) discover(ctx context.Context) (string, error) {
	info, err := os.Stat(g.roomDir)
	if errors.Is(err, os.ErrNotExist) || (err == nil && !info.IsDir()) {
		return "missing_work_dir", nil
	}
	if err != nil {
		return "", err
	}
	g.executable, err = exec.LookPath("git")
	if errors.Is(err, exec.ErrNotFound) {
		return "git_unavailable", nil
	}
	if err != nil {
		return "", err
	}
	g.root = g.roomDir
	root, stderr, err := g.run(ctx, 16<<10, "rev-parse", "--show-toplevel")
	if err != nil {
		if strings.Contains(stderr, "not a git repository") || strings.Contains(stderr, "must be run in a work tree") {
			return "not_repository", nil
		}
		return "", err
	}
	if root.truncated {
		return "", errors.New("git worktree path is too long")
	}
	g.root = normalizeDirPath(strings.TrimSuffix(strings.TrimSuffix(root.String(), "\n"), "\r"))
	if !isPathWithin(g.root, g.roomDir) || isProtectedQInternal(g.dataDir, g.root) {
		return "", errors.New("unexpected Git worktree path")
	}
	// A worktree's clean filters can run commands even for read-only Git operations.
	filters, _, err := g.run(ctx, 64<<10, "config", "--null", "--name-only", "--get-regexp", `^filter\..*\.(clean|process|required)$`)
	if err != nil && !hasGitExitCode(err, 1) {
		return "", err
	}
	if filters.truncated {
		return "", errors.New("too many Git filters")
	}
	for _, key := range strings.Split(filters.String(), "\x00") {
		if key == "" {
			continue
		}
		value := ""
		if strings.HasSuffix(key, ".required") {
			value = "false"
		}
		g.settings = append(g.settings, "-c", key+"="+value)
	}
	return "ready", nil
}

func (g gitWorktree) changedFiles(ctx context.Context) ([]roomChangedFile, bool, error) {
	scope, err := filepath.Rel(g.root, g.roomDir)
	if err != nil {
		return nil, false, err
	}
	status, _, err := g.run(ctx, maxStatusBytes, "status", "--porcelain=v1", "-z", "--untracked-files=all", "--no-renames", "--ignore-submodules=all", "--", filepath.ToSlash(scope))
	if err != nil {
		return nil, false, err
	}
	files := make([]roomChangedFile, 0)
	for records := status.String(); records != ""; {
		if err := ctx.Err(); err != nil {
			return nil, false, err
		}
		var entry string
		var complete bool
		entry, records, complete = strings.Cut(records, "\x00")
		if !complete || len(entry) < 4 || entry[2] != ' ' || !g.allowsFile(entry[3:]) {
			continue
		}
		if len(files) == maxChangedFiles {
			return files, true, nil
		}
		files = append(files, roomChangedFile{Path: entry[3:], Index: entry[:1], Worktree: entry[1:2]})
	}
	return files, status.truncated, nil
}

func (g gitWorktree) allowsFile(path string) bool {
	rel := filepath.FromSlash(path)
	if !utf8.ValidString(path) || !filepath.IsLocal(rel) {
		return false
	}
	target := filepath.Join(g.root, rel)
	if !isPathWithin(g.roomDir, target) || isProtectedQInternal(g.dataDir, target) {
		return false
	}
	resolved, err := filepath.EvalSymlinks(target)
	if err == nil {
		return isPathWithin(g.roomDir, resolved) && !isProtectedQInternal(g.dataDir, resolved)
	}
	// Git can still show a deleted file's committed or staged content.
	return errors.Is(err, os.ErrNotExist)
}

func (g gitWorktree) patch(ctx context.Context, file roomChangedFile) (roomFilePatch, error) {
	var patch roomFilePatch
	args := []string{"diff", "--no-color", "--no-ext-diff", "--no-textconv", "--no-renames", "--ignore-submodules=all"}
	if file.Index == "?" {
		info, err := os.Lstat(filepath.Join(g.root, filepath.FromSlash(file.Path)))
		if err != nil {
			return patch, err
		}
		if !info.Mode().IsRegular() && info.Mode()&os.ModeSymlink == 0 {
			return patch, nil
		}
		out, _, err := g.run(ctx, maxPatchBytes, append(args, "--no-index", "--", "/dev/null", file.Path)...)
		if err != nil && !hasGitExitCode(err, 1) {
			return patch, err
		}
		return roomFilePatch{Unstaged: out.String(), Truncated: out.truncated}, nil
	}
	if file.Index != " " {
		out, _, err := g.run(ctx, maxPatchBytes, append(args, "--cached", "--", file.Path)...)
		if err != nil {
			return patch, err
		}
		patch.Staged, patch.Truncated = out.String(), out.truncated
	}
	if file.Worktree != " " {
		out, _, err := g.run(ctx, maxPatchBytes, append(args, "--", file.Path)...)
		if err != nil {
			return patch, err
		}
		patch.Unstaged, patch.Truncated = out.String(), patch.Truncated || out.truncated
	}
	return patch, nil
}

func hasGitExitCode(err error, code int) bool {
	var exit *exec.ExitError
	return errors.As(err, &exit) && exit.ExitCode() == code
}

type gitOutput struct {
	buffer    bytes.Buffer
	limit     int
	truncated bool
}

func (out *gitOutput) Write(data []byte) (int, error) {
	keep := min(len(data), out.limit-out.buffer.Len())
	_, _ = out.buffer.Write(data[:keep])
	out.truncated = out.truncated || keep < len(data)
	return len(data), nil
}

func (out *gitOutput) String() string { return out.buffer.String() }

func (g gitWorktree) run(ctx context.Context, limit int, args ...string) (*gitOutput, string, error) {
	options := []string{"--no-pager", "--literal-pathspecs", "-c", "core.fsmonitor=false"}
	options = append(options, g.settings...)
	cmd := exec.CommandContext(ctx, g.executable, append(options, args...)...)
	configureGitCommand(cmd)
	cmd.Dir = g.root
	cmd.WaitDelay = 500 * time.Millisecond
	for _, variable := range os.Environ() {
		if !strings.HasPrefix(strings.ToUpper(variable), "GIT_") {
			cmd.Env = append(cmd.Env, variable)
		}
	}
	cmd.Env = append(cmd.Env, "LC_ALL=C", "GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0", "GIT_NO_LAZY_FETCH=1", "GIT_ALLOW_PROTOCOL=", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull)
	output, stderr := &gitOutput{limit: limit}, &gitOutput{limit: 4096}
	cmd.Stdout, cmd.Stderr = output, stderr
	err := cmd.Run()
	return output, stderr.String(), err
}
