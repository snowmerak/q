package task

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestGetSkillResourceForWorkDir(t *testing.T) {
	workDir := t.TempDir()
	dir := filepath.Join(workDir, ".q", "skills", "garden")
	refs := filepath.Join(dir, "references")
	if err := os.MkdirAll(refs, 0o755); err != nil {
		t.Fatal(err)
	}
	const entry = "---\r\nname: Garden\r\n---\r\n\r\n  Plant seeds.\r\n"
	const guide = "  Water the seedlings.\r\n\n"
	outside := filepath.Join(filepath.Dir(dir), "secret.txt")
	for p, data := range map[string]string{
		filepath.Join(dir, "SKILL.md"):     entry,
		filepath.Join(refs, "guide.md"):    guide,
		filepath.Join(refs, "large.txt"):   strings.Repeat("x", maxSkillResourceBytes+1),
		filepath.Join(refs, "invalid.txt"): "\xff",
		outside:                            "outside the skill directory",
	} {
		if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	store := NewSkillStore()
	for _, tc := range []struct{ input, path, contents string }{
		{"", "SKILL.md", entry},
		{" . ", "SKILL.md", entry},
		{` references\sub\..\guide.md `, "references/guide.md", guide},
	} {
		sk, content, rel, err := store.GetSkillResourceForWorkDir(workDir, " gARden ", tc.input)
		if err != nil || sk.Name != "Garden" || content != tc.contents || rel != tc.path {
			t.Fatalf("resource %q = (%+v, %q, %q, %v)", tc.input, sk, content, rel, err)
		}
	}
	for _, input := range []string{
		"../secret.txt", "references/../../secret.txt", "/SKILL.md", `\SKILL.md`,
		`C:\SKILL.md`, `D:SKILL.md`, "references/..", "SKILL.md\x00", "references",
		"references/large.txt", "references/invalid.txt",
	} {
		if _, _, _, err := store.GetSkillResourceForWorkDir(workDir, "garden", input); err == nil {
			t.Errorf("invalid path %q succeeded", input)
		}
	}
	t.Run("symlink escape", func(t *testing.T) {
		rel := "references/escape.txt"
		if err := os.Symlink(outside, filepath.Join(refs, "escape.txt")); err != nil {
			if runtime.GOOS != "windows" {
				t.Fatal(err)
			}
			link := exec.Command("cmd", "/c", "mklink", "/J", filepath.Join(refs, "outside"), filepath.Dir(outside))
			hideSubprocessWindow(link)
			if output, err := link.CombinedOutput(); err != nil {
				t.Fatalf("create test junction: %v (%s)", err, output)
			}
			rel = "references/outside/secret.txt"
		}
		if _, _, _, err := store.GetSkillResourceForWorkDir(workDir, "garden", rel); err == nil {
			t.Fatal("resource symlink outside the skill directory succeeded")
		}
	})
}
