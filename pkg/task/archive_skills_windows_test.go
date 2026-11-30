//go:build windows

package task

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestSkillStoreDiscoversWindowsJunction(t *testing.T) {
	base := t.TempDir()
	target := filepath.Join(base, "ego-target")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	const body = "---\nname: junction-skill\ndescription: Browser automation skill linked via Windows junction.\n---\n\n# Junction Skill\n"
	if err := os.WriteFile(filepath.Join(target, "SKILL.md"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}

	skillsRoot := filepath.Join(base, "skills")
	if err := os.MkdirAll(skillsRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(skillsRoot, "junction-skill")
	mklink := exec.Command("cmd", "/c", "mklink", "/J", link, target)
	hideSubprocessWindow(mklink)
	if out, err := mklink.CombinedOutput(); err != nil {
		t.Fatalf("mklink /J failed: %v (%s)", err, strings.TrimSpace(string(out)))
	}

	store := NewSkillStore(skillsRoot)
	listed := store.ListSkills()
	if len(listed) != 1 || listed[0].Name != "junction-skill" {
		t.Fatalf("ListSkills() = %+v, want junction-skill", listed)
	}

	sk, raw, err := store.GetSkill("junction-skill")
	if err != nil {
		t.Fatalf("GetSkill(junction-skill): %v", err)
	}
	if sk.Name != "junction-skill" || !strings.Contains(raw, "# Junction Skill") {
		t.Fatalf("unexpected GetSkill result: summary=%+v raw=%q", sk, raw)
	}

	hits := store.SearchSkills(t.Context(), "", "junction", 5)
	if len(hits) == 0 || hits[0].Name != "junction-skill" {
		t.Fatalf("SearchSkills() = %+v, want junction-skill", hits)
	}
}
