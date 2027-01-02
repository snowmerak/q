package task

import (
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

func TestDraftWithCopiedLines(t *testing.T) {
	lines := []string{"# 제1장: 엄격한 질서", "", "마지막 문장"}
	refs := strings.Split(FormatLineAnchors(lines, 1), "\n")
	if start, end, err := DraftRange(lines, refs[0], refs[2]); err != nil || start != 1 || end != 3 {
		t.Fatal(start, end, err)
	}
	if _, _, err := DraftRange(lines, refs[2], refs[0]); err == nil {
		t.Fatal("accepted reversed anchors")
	}
	lines[2] = "수정된 문장"
	if _, _, err := DraftRange(lines, refs[0], refs[2]); err == nil || !strings.Contains(err.Error(), "stale end_anchor") || strings.Contains(err.Error(), "마지막 문장") {
		t.Fatal(err)
	}
}
