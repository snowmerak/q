package q3

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"

	llm "github.com/snowmerak/q/v3/pkg/llm"
)

const repetitionNudge = `Q3 host reminder (not a user request or authorization): recent tool calls appear to be repeating without new evidence. Review the last results and the original goal. Do not retry the same approach unless you can identify what changed. Verify uncertain effects before repeating any action and respect denials. Use a different approach, or ask one focused question if input is missing. If finished or genuinely blocked, report the outcome honestly and use task_complete if a task is open.`

const (
	historySize     = 64
	maxCycle        = 16
	repeatThreshold = 75
	strongThreshold = 90
)

// Compared in memory only. Neither arguments nor tool output go into the reminder.
type toolSample struct{ name, args, result, searchScope string }

func sampleTool(c llm.ToolCall, result, previous string) (toolSample, bool) {
	name := c.Function.Name
	failed := strings.HasPrefix(result, "Error:") || strings.HasPrefix(result, "tool failed:")
	if name == "ask_to_user" || strings.HasPrefix(result, "Interrupted;") || strings.HasPrefix(result, "Not executed") || strings.HasPrefix(result, "Batch not executed") {
		return toolSample{}, false
	}
	// Retrying a rejected argument with a different guess is still the
	// same validation failure. Keep distinct results and successful writes.
	if strings.HasPrefix(result, "Error: unknown memory key") && name == "remember" {
		return toolSample{name: name, result: "unknown memory key"}, true
	}
	if strings.HasPrefix(result, "Error: "+name+".") || strings.HasPrefix(result, "Error: "+name+" requires ") ||
		strings.HasPrefix(result, "Error: "+name+" has an unknown argument") ||
		name == "remember" && (strings.HasPrefix(result, "Error: name and address ") || strings.HasPrefix(result, "Error: supply a short value")) {
		return toolSample{name: name, result: result}, true
	}
	var launchedID string
	if !failed {
		switch name {
		case "task_start", "task_complete", "memory_complete_work", "response_submit", "response_write", "response_edit", "response_append":
			return toolSample{}, false
		case "wait", "cmd_status":
			var job map[string]json.RawMessage
			if json.Unmarshal([]byte(result), &job) != nil || string(job["done"]) != "true" {
				return toolSample{}, false
			}
			// A repeated run_command → wait cycle gets a fresh job ID each
			// time. Retain IDs for independent jobs, and always compare output.
			var launch struct {
				ID     string `json:"command_id"`
				Status string
			}
			if json.Unmarshal([]byte(previous), &launch) == nil && launch.Status == "running" && launch.ID != "" && string(job["command_id"]) == string(promptJSON(launch.ID)) {
				launchedID = launch.ID
				delete(job, "command_id")
				result = string(promptJSON(job))
			}
		case "run_command":
			var job struct{ Status string }
			if json.Unmarshal([]byte(result), &job) == nil && job.Status == "running" {
				result = "running"
			}
		}
	}

	// Ignore the fresh artifact ID on an otherwise identical Loom preview.
	if strings.HasPrefix(result, "Output exceeded inline limit (") {
		if header, preview, ok := strings.Cut(result, "\n\nPreview:\n"); ok {
			size, _, found := strings.Cut(header, " and was stored as Loom artifact loom://")
			if found {
				result = size + "\n" + preview
			}
		}
	}

	args := strings.TrimSpace(c.Function.Arguments)
	var searchScope string
	var fields map[string]any
	dec := json.NewDecoder(strings.NewReader(args))
	dec.UseNumber()
	if json.Valid([]byte(args)) && dec.Decode(&fields) == nil && fields != nil {
		switch name {
		case "run_command":
			if fields["async"] == false {
				delete(fields, "async")
			}
		case "wait", "cmd_status":
			if launchedID != "" && fields["command_id"] == launchedID {
				delete(fields, "command_id")
			}
		case "read_file", "edit_file", "write_file", "list_directory", "search_files":
			if file, ok := fields["path"].(string); ok && file != "" {
				fields["path"] = filepath.Clean(file)
				if name == "read_file" {
					if fields["start_line"] == json.Number("1") {
						delete(fields, "start_line")
					}
					if fields["end_line"] == json.Number("0") {
						delete(fields, "end_line")
					}
				}
				if failed {
					// A new guess at the same stale anchor is the same failed strategy.
					fields = map[string]any{"path": fields["path"]}
					if name == "edit_file" && strings.HasPrefix(result, "tool failed: stale ") && strings.Contains(result, "_anchor ") {
						if _, current, ok := strings.Cut(result, " (current "); ok {
							result = "tool failed: stale anchor (current " + current
						}
					}
				}
			}
		}
		args = string(promptJSON(fields))
		// A reworded query can still be the same strategy. A new directory,
		// page, or collection is independent even when it returns no matches.
		switch name {
		case "search_files":
			delete(fields, "pattern")
			searchScope = string(promptJSON(fields))
		case "search_skills", "search_archive":
			delete(fields, "query")
			searchScope = string(promptJSON(fields))
		}
	}
	return toolSample{name, args, result, searchScope}, true
}

// Walk complete batches newest first, including earlier reminders so we can
// distinguish a return to an old strategy from a different stalled task.
func recentTools(history []llm.Message) []observation {
	recent := make([]observation, 0, min(historySize, len(history)/2))
	for end := len(history); end > 0 && len(recent) < historySize; {
		i := end - 1
		for i >= 0 && history[i].Role == llm.RoleTool {
			i--
		}
		if i < 0 || i == end-1 || history[i].Role != llm.RoleAssistant || !completeGroups(history[i:end]) {
			break
		}
		calls := history[i].ToolCalls
		for j := end - 1; j > i && len(recent) < historySize; j-- {
			m := history[j]
			k := slices.IndexFunc(calls, func(c llm.ToolCall) bool { return c.ID == m.ToolCallID })
			previous := ""
			if j == i+1 && i > 0 && history[i-1].Role == llm.RoleTool {
				previous = history[i-1].Content
			}
			sample, ok := sampleTool(calls[k], m.Content, previous)
			if !ok {
				return recent
			}
			recent = append(recent, observe(j, sample))
		}
		end = i
	}
	return recent
}
