package app_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/snowmerak/q/v2/pkg/app"
	"github.com/snowmerak/q/v2/pkg/domain"
)

func TestRoomFileChangesScopesAndSeparatesGitDiffs(t *testing.T) {
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("Git is not installed")
	}
	ctx := t.Context()
	repo := t.TempDir()
	workdir := filepath.Join(repo, "workspace")
	if err := os.Mkdir(workdir, 0o755); err != nil {
		t.Fatal(err)
	}
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.CommandContext(ctx, git, append([]string{"-C", repo, "-c", "user.name=Q Test", "-c", "user.email=q@example.invalid"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	writeFile := func(path, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(repo, filepath.FromSlash(path)), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	runGit("init", "--quiet")
	runGit("config", "core.autocrlf", "false")
	writeFile(".gitignore", "*.ignored\n")
	writeFile("workspace/example.txt", "original\n")
	writeFile("outside.txt", "outside\n")
	runGit("add", "--all")
	runGit("commit", "--quiet", "-m", "Initial fixture")
	writeFile("workspace/example.txt", "staged example\n")
	runGit("add", "--", "workspace/example.txt")
	writeFile("workspace/example.txt", "working example\n")
	const newPath = "workspace/new file #.txt"
	writeFile(newPath, "new example\n")
	writeFile("workspace/private.ignored", "ignored example\n")
	writeFile("outside.txt", "outside change\n")

	a, err := app.Open(ctx, app.Options{DataDir: t.TempDir(), ListenOverride: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = a.Close(context.Background()) }()
	rdb := a.RDB()
	persona, err := rdb.Personas().Create(ctx, domain.Persona{Name: "Alex"})
	if err != nil {
		t.Fatal(err)
	}
	room, err := rdb.Rooms().Create(ctx, domain.Room{
		Title: "Source room", Mode: domain.RoomModeDirect, PersonaID: persona.ID, PersonaSnapshot: persona, WorkDir: workdir,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	route := "/api/v1/rooms/" + room.ID + "/file-changes"
	request := func(handler http.Handler, host, remote, path string, wantCode int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "http://"+host+path, nil)
		req.RemoteAddr = remote
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != wantCode {
			t.Fatalf("GET %s = %d, want %d: %s", path, rec.Code, wantCode, rec.Body.String())
		}
		return rec
	}
	handler := a.Handler()
	get := func(path string, wantCode int) *httptest.ResponseRecorder {
		t.Helper()
		return request(handler, "127.0.0.1:17070", "127.0.0.1:38422", path, wantCode)
	}
	list := get(route, http.StatusOK)
	var payload struct {
		State string `json:"state"`
		Files []struct {
			Path     string `json:"path"`
			Index    string `json:"index"`
			Worktree string `json:"worktree"`
		} `json:"files"`
	}
	if err := json.Unmarshal(list.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.State != "ready" || len(payload.Files) != 2 {
		t.Fatalf("unexpected Git changes: %s", list.Body.String())
	}
	if first := payload.Files[0]; first.Path != "workspace/example.txt" || first.Index != "M" || first.Worktree != "M" {
		t.Errorf("unexpected tracked file: %+v", first)
	}
	if second := payload.Files[1]; second.Path != newPath || second.Index != "?" {
		t.Errorf("unexpected untracked file: %+v", second)
	}
	readPatch := func(path string) (string, string) {
		t.Helper()
		rec := get(route+"?path="+url.QueryEscape(path), http.StatusOK)
		var patch struct {
			Staged   string `json:"staged"`
			Unstaged string `json:"unstaged"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &patch); err != nil {
			t.Fatal(err)
		}
		return patch.Staged, patch.Unstaged
	}
	staged, unstaged := readPatch("workspace/example.txt")
	if !strings.Contains(staged, "+staged example") || !strings.Contains(unstaged, "+working example") {
		t.Errorf("staged = %q, worktree = %q", staged, unstaged)
	}
	staged, unstaged = readPatch(newPath)
	if staged != "" || !strings.Contains(unstaged, "+new example") {
		t.Errorf("unexpected untracked patch: staged = %q, worktree = %q", staged, unstaged)
	}
	get(route+"?path=outside.txt", http.StatusNotFound)
	get(route+"?path="+url.QueryEscape("../outside.txt"), http.StatusNotFound)
	request(handler, "127.0.0.1", "192.0.2.10:38422", route, http.StatusForbidden)
	request(handler, "remote.example", "127.0.0.1:38422", route, http.StatusForbidden)
	request(a.MobileHandler(), "127.0.0.1", "127.0.0.1:38422", route, http.StatusNotFound)
}
