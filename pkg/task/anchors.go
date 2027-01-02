package task

import (
	"errors"
	"fmt"
	"hash/fnv"
	"regexp"
	"strconv"
	"strings"
)

const lineAnchorAlphabet = "ZPMQVRWSNKTXJBYH"

// Models sometimes copy the whole response_read line. Only the leading
// line number and two hash characters identify the anchor.
var lineAnchorRE = regexp.MustCompile(`^(\d+)#([` + lineAnchorAlphabet + `]{2})`)

func lineHash(content string, lineNum int) string {
	h := fnv.New32a()
	_, _ = fmt.Fprintf(h, "%d:%s", lineNum, content)
	sum := h.Sum32()
	return string([]byte{lineAnchorAlphabet[sum%16], lineAnchorAlphabet[(sum/16)%16]})
}

// FormatLineAnchors numbers the lines of a response draft.
func FormatLineAnchors(lines []string, startLine int) string {
	var b strings.Builder
	for i, line := range lines {
		if i > 0 {
			b.WriteByte('\n')
		}
		n := startLine + i
		fmt.Fprintf(&b, "%d#%s:%s", n, lineHash(line, n), line)
	}
	return b.String()
}

func checkAnchors(lines []string, start int, startHash string, end int, endHash, source string) error {
	if end > len(lines) {
		return fmt.Errorf("anchor line %d out of range (%d lines)", end, len(lines))
	}
	if got := lineHash(lines[start-1], start); got != startHash {
		return fmt.Errorf("stale start_anchor %d#%s (current %d#%s); re-read %s", start, startHash, start, got, source)
	}
	if got := lineHash(lines[end-1], end); got != endHash {
		return fmt.Errorf("stale end_anchor %d#%s (current %d#%s); re-read %s", end, endHash, end, got, source)
	}
	return nil
}

// DraftRange verifies both endpoints against the current draft.
func DraftRange(lines []string, first, last string) (int, int, error) {
	start, a, end, b, err := ParseEditAnchors(first, last)
	if err != nil {
		return 0, 0, err
	}
	return start, end, checkAnchors(lines, start, a, end, b, "draft with response_read")
}

// ParseEditAnchors checks syntax only. Verify hashes against the draft at execution.
func ParseEditAnchors(start, end string) (int, string, int, string, error) {
	if end == "" {
		end = start
	}
	startLine, startHash, ok1 := parseAnchorToken(start)
	endLine, endHash, ok2 := parseAnchorToken(end)
	if !ok1 || !ok2 || endLine < startLine {
		return 0, "", 0, "", errors.New("invalid LINE#HASH anchor(s). Use start_anchor and optional end_anchor from response_read in ascending order, e.g. 1#ZJ")
	}
	return startLine, startHash, endLine, endHash, nil
}

func parseAnchorToken(value string) (int, string, bool) {
	m := lineAnchorRE.FindStringSubmatch(strings.TrimSpace(value))
	if m == nil {
		return 0, "", false
	}
	n, err := strconv.Atoi(m[1])
	if err != nil || n < 1 {
		return 0, "", false
	}
	return n, m[2], true
}
