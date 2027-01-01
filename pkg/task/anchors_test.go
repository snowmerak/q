package task

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseAnchorPrefix(t *testing.T) {
	for _, input := range []string{"1#ZJ", "1#ZJ:# 제1장: 엄격한 질서", " 1#ZJ  제목", "1#ZJ:", "1#ZJ:2#PM:다른 줄", "1#ZJ본문"} {
		n, hash, ok := parseAnchorToken(input)
		if !ok || n != 1 || hash != "ZJ" {
			t.Errorf("could not parse %q: %d %q %t", input, n, hash, ok)
		}
	}
	for _, input := range []string{"", "1#Z:제목", "0#ZJ:제목", "-1#ZJ", "1#AA:1#ZJ", "본문 1#ZJ", "999999999999999999999#ZJ"} {
		if _, _, ok := parseAnchorToken(input); ok {
			t.Errorf("accepted invalid anchor %q", input)
		}
	}
}

func TestEditFileWithCopiedLines(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "chapter.md")
	const original = "# 제1장: 엄격한 질서\n\n마지막 문장\n유지할 문장\n"
	if err := os.WriteFile(path, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	r := NewRegistry(RegistryDeps{})
	call := CallContext{WorkDir: dir, AllowedRoots: []string{dir}}
	read, err := r.Execute(t.Context(), call, "read_file", `{"path":"chapter.md"}`)
	if err != nil || read.IsError {
		t.Fatalf("read: %v %v", read, err)
	}
	lines := strings.Split(read.Content, "\n")
	edit := func(start, end, text, wantError, wantFile string) {
		t.Helper()
		args, err := json.Marshal(map[string]string{"path": "chapter.md", "start_anchor": start, "end_anchor": end, "new_content": text})
		if err != nil {
			t.Fatal(err)
		}
		out, err := r.Execute(t.Context(), call, "edit_file", string(args))
		if err != nil || out.IsError != (wantError != "") || !strings.Contains(out.Content, wantError) {
			t.Fatalf("edit: %v %v", out, err)
		}
		if out.IsError && (strings.Contains(out.Content, "엄격한 질서") || strings.Contains(out.Content, "마지막 문장")) {
			t.Fatal("error echoed the copied line")
		}
		got, err := os.ReadFile(path)
		if err != nil || string(got) != wantFile {
			t.Fatalf("file after edit: %q %v", got, err)
		}
	}
	edit(lines[2], lines[0], "x", "invalid LINE#HASH", original)
	edit(lines[0], lines[1], "제목\n", "", "제목\n\n마지막 문장\n유지할 문장\n")
	edit(lines[0], "", "x", "stale start_anchor", "제목\n\n마지막 문장\n유지할 문장\n")
	const revised = "제목\n\n수정된 문장\n유지할 문장\n"
	edit(lines[2], "", "수정된 문장", "", revised)
	edit(lines[1], lines[2], "x", "stale end_anchor", revised)
}
