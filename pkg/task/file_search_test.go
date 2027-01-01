package task

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func putSearchFile(t *testing.T, dir, name, contents string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
	return p
}

func runFileSearch(t *testing.T, r *Registry, call CallContext, raw string) string {
	t.Helper()
	out, err := r.Execute(t.Context(), call, "search_files", raw)
	if err != nil || out.IsError {
		t.Fatalf("%s: %v %s", raw, err, out.Content)
	}
	return out.Content
}

func TestSearchFilesTool(t *testing.T) {
	r := NewRegistry(RegistryDeps{})
	spec, ok := r.Lookup("search_files")
	if !ok || spec.Risk != RiskRead {
		t.Fatal("expected normal read tool")
	}
	call := CallContext{WorkDir: t.TempDir(), DataDir: t.TempDir()}
	putSearchFile(t, call.WorkDir, ".gitignore", "ignore.go\n")
	putSearchFile(t, call.WorkDir, "src/a.go", "before\r\n인증 Test.Item\r\nafter\r\n")
	putSearchFile(t, call.WorkDir, "b.go", "TestXItem\n")
	putSearchFile(t, call.WorkDir, "a.txt", "Test.Item\n")
	for _, name := range []string{"ignore.go", ".env.go", ".cache/hidden.go"} {
		putSearchFile(t, call.WorkDir, name, "Test.Item")
	}
	putSearchFile(t, call.WorkDir, "binary.go", "Test.Item\x00secret")
	got := runFileSearch(t, r, call, `{"pattern":"Test.Item","glob":"*.go","context":1}`)
	anchor, err := r.Execute(t.Context(), call, "read_file", `{"path":"src/a.go","start_line":2,"end_line":2}`)
	if err != nil || anchor.IsError || !strings.Contains(got, "> "+anchor.Content) || !strings.Contains(got, "before") || !strings.Contains(got, "after") || !strings.Contains(got, "src/a.go") || strings.Count(got, "Test.Item") != 1 {
		t.Fatalf("read=%+v search=%q", anchor, got)
	}
	got = runFileSearch(t, r, call, `{"pattern":"^test.item$","regex":true,"ignore_case":true,"glob":"*.go"}`)
	if !strings.Contains(got, "TestXItem") || strings.Contains(got, "Test.Item") {
		t.Fatal(got)
	}
	got = runFileSearch(t, r, call, `{"pattern":"인증","path":"src/a.go"}`)
	if !strings.Contains(got, anchor.Content) {
		t.Fatal(got)
	}
	got = runFileSearch(t, r, call, `{"pattern":"Test","limit":1}`)
	if !strings.Contains(got, "a.txt") || !strings.Contains(got, "truncated") || strings.Contains(got, "b.go") {
		t.Fatal(got)
	}
}

func TestSearchFilesIndexAndRefresh(t *testing.T) {
	r := NewRegistry(RegistryDeps{})
	call := CallContext{WorkDir: t.TempDir(), DataDir: t.TempDir()}
	putSearchFile(t, call.WorkDir, ".git/HEAD", "ref: refs/heads/main")
	putSearchFile(t, call.WorkDir, ".gitignore", "ignored/\n")
	putSearchFile(t, call.WorkDir, "ignored/no.go", "identifierUnique")
	file := putSearchFile(t, call.WorkDir, "one.go", "identifierUnique\n")
	for _, name := range []string{"two.go", "three.go", "four.go", "five.go"} {
		putSearchFile(t, call.WorkDir, name, "unrelated\n")
	}
	const q = `{"pattern":"identifierUnique","glob":"*.go"}`
	first := runFileSearch(t, r, call, q)
	if !strings.Contains(first, "one.go") || strings.Contains(first, "no.go") {
		t.Fatal(first)
	}
	dir := filepath.Join(call.DataDir, "index", "file-search-v1")
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("indexed a one-off query: %v", err)
	}
	if got := runFileSearch(t, r, call, q); got != first {
		t.Fatalf("direct %s indexed %s", first, got)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("no cache: %v %v", entries, err)
	}
	guard, _ := newPathGuard(nil, call.DataDir, call.WorkDir)
	paths, used := new(searchIndexCache).candidates(t.Context(), guard, guard.workDir, "identifierUnique", nil)
	if !used || len(paths) != 1 || paths[0] != "one.go" {
		t.Fatalf("expected selective index: %v %v", paths, used)
	}
	putSearchFile(t, call.WorkDir, "two.go", "updated identifierUnique\n")
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	got := runFileSearch(t, r, call, q)
	if !strings.Contains(got, "two.go") || strings.Contains(got, "one.go") {
		t.Fatal(got)
	}
	putSearchFile(t, call.WorkDir, ".gitignore", "ignored/\ntwo.go\n")
	if got := runFileSearch(t, r, call, q); !strings.Contains(got, "No matches") {
		t.Fatal(got)
	}
}

func TestSearchFilesBounds(t *testing.T) {
	r := NewRegistry(RegistryDeps{})
	base := t.TempDir()
	call := CallContext{WorkDir: filepath.Join(base, "repo"), DataDir: filepath.Join(base, "repo", "qdata")}
	putSearchFile(t, call.WorkDir, ".git/HEAD", "ref: refs/heads/main")
	putSearchFile(t, call.WorkDir, "text.txt", "needle visible")
	secret := putSearchFile(t, call.DataDir, "config.json", "needle secret")
	putSearchFile(t, call.DataDir, "index/hidden", "needle secret")
	outside := putSearchFile(t, base, "outside.txt", "needle outside")
	_ = os.Symlink(secret, filepath.Join(call.WorkDir, "alias.txt"))
	_ = os.Symlink(outside, filepath.Join(call.WorkDir, "escape.txt"))
	for range 2 {
		got := runFileSearch(t, r, call, `{"pattern":"needle"}`)
		if !strings.Contains(got, "visible") || strings.Contains(got, "secret") || strings.Contains(got, "outside") {
			t.Fatal(got)
		}
	}
	if _, err := os.Stat(filepath.Join(call.DataDir, "index", "file-search-v1")); !os.IsNotExist(err) {
		t.Fatal("indexed an ancestor of Q data")
	}
	if got := runFileSearch(t, r, call, `{"pattern":"needle","path":"../outside.txt"}`); !strings.Contains(got, "outside") {
		t.Fatal(got)
	}
	call.AllowedRoots = []string{call.WorkDir}
	for _, q := range []string{`{"path":"../outside.txt","pattern":"needle"}`, `{"path":"qdata/config.json","pattern":"needle"}`, `{"pattern":"[","regex":true}`, `{"pattern":"x","glob":"["}`, `{"pattern":"x","context":6}`, `{"pattern":"x","limit":0}`, `{}`} {
		got, _ := r.Execute(t.Context(), call, "search_files", q)
		if !got.IsError {
			t.Fatalf("accepted %s: %s", q, got.Content)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	got, _ := r.Execute(ctx, call, "search_files", `{"pattern":"x"}`)
	if !got.IsError {
		t.Fatal("canceled request succeeded")
	}
	putSearchFile(t, call.WorkDir, "large.txt", strings.Repeat(strings.Repeat("한", 500)+"\n", 70))
	text := runFileSearch(t, r, call, `{"pattern":"한"}`)
	if !utf8.ValidString(text) || len(text) >= 16384 || !strings.Contains(text, "truncated after") {
		t.Fatalf("output length: %d", len(text))
	}
}

func TestSearchFilesCacheEviction(t *testing.T) {
	dir := t.TempDir()
	for i, prefix := range []string{"a", "b", "c", "z"} {
		name := strings.Repeat(prefix, 64)
		putSearchFile(t, dir, filepath.Join(name, "data"), "123")
		at := time.Unix(1700000000+int64(i), 0)
		if err := os.Chtimes(filepath.Join(dir, name), at, at); err != nil {
			t.Fatal(err)
		}
	}
	trimSearchCache(dir, 2, 100)
	entries, _ := os.ReadDir(dir)
	if len(entries) != 3 || entries[0].Name() != strings.Repeat("b", 64) {
		t.Fatal(entries)
	}
	trimSearchCache(dir, 2, 3)
	entries, _ = os.ReadDir(dir)
	if len(entries) != 2 || entries[0].Name() != strings.Repeat("c", 64) {
		t.Fatal(entries)
	}
}

func TestListDirectoryEmptyResult(t *testing.T) {
	root := t.TempDir()
	call := CallContext{WorkDir: root, AllowedRoots: []string{root}}
	reg := NewRegistry(RegistryDeps{})
	check := func(want string) {
		t.Helper()
		out, err := reg.Execute(t.Context(), call, "list_directory", `{"path":"sub"}`)
		if err != nil || out.IsError || out.Content != want {
			t.Fatalf("list_directory: got %+v, err=%v, want %q", out, err, want)
		}
	}
	putSearchFile(t, root, ".qignore", "*.bak\n")
	if err := os.Mkdir(filepath.Join(root, "sub"), 0700); err != nil {
		t.Fatal(err)
	}
	check("Directory read succeeded. Directory is empty.")
	putSearchFile(t, root, "sub/hidden.bak", "ignored")
	check("Directory read succeeded. All entries ignored.")
	putSearchFile(t, root, "sub/visible.txt", "visible")
	check("file\tvisible.txt")
}

func TestProjectDiscoveryRules(t *testing.T) {
	root := t.TempDir()
	putSearchFile(t, root, ".qignore", "secret/\n*.bak\n!keep.bak\n")
	putSearchFile(t, root, "secret/token", "needle private")
	putSearchFile(t, root, "test.bak", "needle excluded")
	putSearchFile(t, root, "keep.bak", "needle public")
	call := CallContext{WorkDir: root, AllowedRoots: []string{root}}
	reg := NewRegistry(RegistryDeps{})
	got := runFileSearch(t, reg, call, `{"pattern":"needle"}`)
	if strings.Contains(got, "private") || strings.Contains(got, "excluded") || !strings.Contains(got, "public") {
		t.Fatal(got)
	}
	out, err := reg.Execute(t.Context(), call, "list_directory", `{"path":"."}`)
	if err != nil || strings.Contains(out.Content, "secret") || !strings.Contains(out.Content, "keep.bak") {
		t.Fatal(err, out)
	}
}
