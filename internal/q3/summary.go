package q3

import (
	"encoding/json"
	"slices"
	"strings"
)

// The model may replace individual sections, but never writes live WorkMemory.
var sections = []string{"current_request", "active_work", "previous_work", "facts"}

func parseSections(text string) (map[string][]string, bool) {
	start, end := strings.IndexByte(text, '{'), strings.LastIndexByte(text, '}')
	if start < 0 || end <= start {
		return nil, false
	}
	body := text[start : end+1]
	var raw map[string]json.RawMessage
	if json.Unmarshal([]byte(body), &raw) != nil {
		// A trailing comma outside the last field is common with local models.
		body = strings.TrimSuffix(strings.TrimSpace(body[:len(body)-1]), ",") + "}"
		if json.Unmarshal([]byte(body), &raw) != nil {
			return nil, false
		}
	}
	out := map[string][]string{}
	for _, key := range sections {
		value, ok := raw[key]
		if !ok || string(value) == "null" {
			continue
		}
		var lines []string
		if json.Unmarshal(value, &lines) != nil {
			var line string
			if json.Unmarshal(value, &line) != nil {
				return nil, false
			}
			lines = []string{line}
		}
		clean := []string{}
		for _, line := range lines {
			if line = strings.TrimSpace(line); line != "" && !slices.Contains(clean, line) {
				clean = append(clean, line)
			}
		}
		out[key] = clean
	}
	return out, len(out) > 0
}

func mergeSummary(old, text string) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return ""
	}
	prev, structured := parseSections(old)
	next, ok := parseSections(text)
	if !ok {
		if strings.ContainsAny(text, "{}") || strings.HasPrefix(text, "[") || strings.HasPrefix(text, "```") || text == "null" {
			return ""
		}
		// Keep compatibility with plain-text models. Never overwrite an existing
		// structured checkpoint with an unvalidated response.
		if !structured {
			return text
		}
		return ""
	}
	if !structured {
		prev = map[string][]string{}
		if old != "" {
			prev["previous_work"] = []string{old}
		}
	}
	populated := false
	for _, key := range sections {
		if lines, present := next[key]; present {
			prev[key] = lines
			populated = populated || len(lines) > 0
		}
		if prev[key] == nil {
			prev[key] = []string{}
		}
	}
	if !populated {
		return ""
	}
	return string(promptJSON(prev))
}
