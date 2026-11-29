package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	goruntime "runtime"
	"testing"

	"github.com/snowmerak/q/v2/pkg/app"
	"github.com/snowmerak/q/v2/pkg/app/config"
)

type fsListDirsResp struct {
	CurrentPath              string `json:"current_path"`
	ParentPath               string `json:"parent_path"`
	Separator                string `json:"separator"`
	RestrictedToAllowedRoots bool   `json:"restricted_to_allowed_roots"`
	Roots                    []struct {
		Label string `json:"label"`
		Path  string `json:"path"`
	} `json:"roots"`
	Breadcrumbs []struct {
		Label string `json:"label"`
		Path  string `json:"path"`
	} `json:"breadcrumbs"`
	Entries []struct {
		Name   string `json:"name"`
		Path   string `json:"path"`
		Hidden bool   `json:"hidden"`
	} `json:"entries"`
	Truncated bool `json:"truncated"`
}

func doBrowseDirs(t *testing.T, h http.Handler, rawPath string, showHidden bool) (int, fsListDirsResp, string) {
	t.Helper()
	qs := url.Values{}
	if rawPath != "" {
		qs.Set("path", rawPath)
	}
	if showHidden {
		qs.Set("show_hidden", "1")
	}
	target := "/api/v1/fs/directories"
	if encoded := qs.Encode(); encoded != "" {
		target += "?" + encoded
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
	var parsed fsListDirsResp
	if rec.Code == http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), &parsed); err != nil {
			t.Fatalf("decode response: %v body=%s", err, rec.Body.String())
		}
	}
	return rec.Code, parsed, rec.Body.String()
}

func TestListDirectoriesFilteringSortingAndErrors(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()
	a, err := app.Open(ctx, app.Options{DataDir: dataDir, ListenOverride: "127.0.0.1:0"})
	if err != nil {
		t.Fatalf("app.Open: %v", err)
	}
	defer func() { _ = a.Close(ctx) }()
	h := a.Handler()

	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "zeta"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "Alpha"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "alpha2"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "Alpha", "nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, ".secret"), 0o755); err != nil {
		t.Fatal(err)
	}
	filePath := filepath.Join(root, "readme.txt")
	if err := os.WriteFile(filePath, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Default: excludes files and hidden directories, sorts case-insensitively.
	code, resp, body := doBrowseDirs(t, h, root, false)
	if code != http.StatusOK {
		t.Fatalf("list root = %d body=%s", code, body)
	}
	if resp.RestrictedToAllowedRoots {
		t.Fatal("expected restricted_to_allowed_roots=false")
	}
	if len(resp.Entries) != 3 {
		t.Fatalf("expected 3 visible dirs, got %+v", resp.Entries)
	}
	if resp.Entries[0].Name != "Alpha" || resp.Entries[1].Name != "alpha2" || resp.Entries[2].Name != "zeta" {
		t.Fatalf("unexpected sort order: %+v", resp.Entries)
	}

	// show_hidden=1 includes .secret.
	code, respHidden, body := doBrowseDirs(t, h, root, true)
	if code != http.StatusOK {
		t.Fatalf("list hidden = %d body=%s", code, body)
	}
	var sawSecret bool
	for _, e := range respHidden.Entries {
		if e.Name == ".secret" && e.Hidden {
			sawSecret = true
		}
	}
	if !sawSecret {
		t.Fatalf("expected .secret with hidden=true, got %+v", respHidden.Entries)
	}

	// Subdirectory navigation sets parent_path and breadcrumbs.
	subPath := resp.Entries[0].Path
	code, subResp, body := doBrowseDirs(t, h, subPath, false)
	if code != http.StatusOK {
		t.Fatalf("list sub = %d body=%s", code, body)
	}
	if subResp.ParentPath != resp.CurrentPath {
		t.Fatalf("expected parent_path=%q, got %q", resp.CurrentPath, subResp.ParentPath)
	}
	if len(subResp.Breadcrumbs) == 0 || subResp.Breadcrumbs[len(subResp.Breadcrumbs)-1].Path != subResp.CurrentPath {
		t.Fatalf("expected trailing breadcrumb to match current_path, got %+v", subResp.Breadcrumbs)
	}

	// Nonexistent path -> 404.
	if code, _, body := doBrowseDirs(t, h, filepath.Join(root, "missing"), false); code != http.StatusNotFound {
		t.Fatalf("expected 404 for missing path, got %d body=%s", code, body)
	}

	// Regular file path -> 400 invalid_input.
	if code, _, body := doBrowseDirs(t, h, filePath, false); code != http.StatusBadRequest {
		t.Fatalf("expected 400 for file path, got %d body=%s", code, body)
	}
}

func TestListDirectoriesAllowedRootsAndProtectedDataDir(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()
	allowedRoot := t.TempDir()
	outsideDir := t.TempDir()

	if err := os.Mkdir(filepath.Join(allowedRoot, "workspace"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(outsideDir, "secret-dir"), 0o755); err != nil {
		t.Fatal(err)
	}

	a, err := app.Open(ctx, app.Options{DataDir: dataDir, ListenOverride: "127.0.0.1:0"})
	if err != nil {
		t.Fatalf("app.Open: %v", err)
	}
	defer func() { _ = a.Close(ctx) }()
	h := a.Handler()

	// Verify protected q internals (dataDir/index, dataDir/blobs) are hidden from dataDir listing and denied directly.
	code, dataResp, body := doBrowseDirs(t, h, dataDir, true)
	if code != http.StatusOK {
		t.Fatalf("list dataDir = %d body=%s", code, body)
	}
	for _, e := range dataResp.Entries {
		if e.Name == "index" || e.Name == "blobs" {
			t.Fatalf("protected q internal dir %q leaked into listing", e.Name)
		}
	}
	for _, internal := range []string{filepath.Join(dataDir, "index"), filepath.Join(dataDir, "blobs")} {
		if code, _, body := doBrowseDirs(t, h, internal, false); code != http.StatusForbidden {
			t.Fatalf("expected 403 for protected %s, got %d body=%s", internal, code, body)
		}
	}
	if goruntime.GOOS == "windows" {
		for _, internal := range []string{filepath.Join(dataDir, "Index"), filepath.Join(dataDir, "BLOBS")} {
			if code, _, body := doBrowseDirs(t, h, internal, false); code != http.StatusForbidden {
				t.Fatalf("expected 403 for mixed-case protected %s on Windows, got %d body=%s", internal, code, body)
			}
		}
	}

	// Non-empty allowed_roots containing only blank strings must fail closed (403), not allow unrestricted browsing.
	blankCfg := config.Default()
	blankCfg.Tools.AllowedRoots = []string{"   ", ""}
	blankBody, _ := json.Marshal(blankCfg)
	blankRec := httptest.NewRecorder()
	h.ServeHTTP(blankRec, httptest.NewRequest(http.MethodPut, "/api/v1/config", bytes.NewReader(blankBody)))
	if blankRec.Code != http.StatusOK {
		t.Fatalf("put blank config = %d body=%s", blankRec.Code, blankRec.Body.String())
	}
	if code, _, body := doBrowseDirs(t, h, "", false); code != http.StatusForbidden {
		t.Fatalf("expected 403 for blank-only allowed_roots, got %d body=%s", code, body)
	}

	// Configure tools.allowed_roots via PUT /api/v1/config.
	cfg := config.Default()
	cfg.Tools.AllowedRoots = []string{allowedRoot}
	cfgBody, _ := json.Marshal(cfg)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/api/v1/config", bytes.NewReader(cfgBody)))
	if rec.Code != http.StatusOK {
		t.Fatalf("put config = %d body=%s", rec.Code, rec.Body.String())
	}

	// Empty path defaults to allowedRoot with empty parent_path and restricted flag.
	code, rootResp, body := doBrowseDirs(t, h, "", false)
	if code != http.StatusOK {
		t.Fatalf("default allowed root = %d body=%s", code, body)
	}
	if !rootResp.RestrictedToAllowedRoots {
		t.Fatal("expected restricted_to_allowed_roots=true")
	}
	if rootResp.ParentPath != "" {
		t.Fatalf("expected empty parent_path at allowed root, got %q", rootResp.ParentPath)
	}
	if len(rootResp.Entries) != 1 || rootResp.Entries[0].Name != "workspace" {
		t.Fatalf("expected workspace entry, got %+v", rootResp.Entries)
	}

	// Outside directory (existing or missing) is rejected with 403 before probing existence.
	if code, _, body := doBrowseDirs(t, h, outsideDir, false); code != http.StatusForbidden {
		t.Fatalf("expected 403 for outside dir, got %d body=%s", code, body)
	}
	if code, _, body := doBrowseDirs(t, h, filepath.Join(outsideDir, "does-not-exist"), false); code != http.StatusForbidden {
		t.Fatalf("expected 403 for missing outside dir, got %d body=%s", code, body)
	}

	// Symlink escaping allowed_roots is omitted from listing and rejected with 403.
	linkPath := filepath.Join(allowedRoot, "escape-link")
	if err := os.Symlink(outsideDir, linkPath); err != nil {
		t.Skipf("symlink creation skipped on this environment: %v", err)
	}
	code, afterLinkResp, body := doBrowseDirs(t, h, allowedRoot, false)
	if code != http.StatusOK {
		t.Fatalf("list allowedRoot with symlink = %d body=%s", code, body)
	}
	for _, e := range afterLinkResp.Entries {
		if e.Name == "escape-link" {
			t.Fatalf("escaping symlink should be omitted from listing, got %+v", afterLinkResp.Entries)
		}
	}
	if code, _, body := doBrowseDirs(t, h, linkPath, false); code != http.StatusForbidden {
		t.Fatalf("expected 403 browsing escaping symlink, got %d body=%s", code, body)
	}
}
