package q3

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/snowmerak/q/v3/pkg/task"
)

// Only the host fills this per-turn ledger, after dispatch. It survives a
// pause but never copies a command, file name, file body or stdout into review.
type executionTrace struct {
	Files    map[string]fileCheck    `json:",omitempty"`
	Jobs     map[string]commandCheck `json:",omitempty"`
	Steps    []executionStep         `json:",omitempty"`
	Proposal string                  `json:",omitempty"`
}

type fileCheck struct {
	Digest  string
	Written bool
}

type commandCheck struct{ Method, Key string }
type executionStep struct{ Label, Key string }

type executionReview struct {
	Summary  string
	ID       string `json:",omitempty"`
	Proposal string `json:",omitempty"`
}

func fingerprint(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:16])
}

func (t *executionTrace) add(label, key string) {
	step := executionStep{label, key}
	if n := len(t.Steps); n > 0 && t.Steps[n-1] == step {
		return
	}
	t.Steps = append(t.Steps, step)
	if len(t.Steps) > 12 {
		t.Steps = t.Steps[1:]
	}
}

func (s *Session) observeExecution(name string, arg toolArguments, result task.ToolOutput) {
	if s.Objective == "" || !s.Pending {
		return
	}
	if result.File == nil && result.Command == nil && !result.IsError {
		return
	}
	if s.Execution == nil {
		s.Execution = &executionTrace{}
	}
	t := s.Execution
	if result.IsError {
		switch name {
		case "edit_file", "write_file", "read_file", "search_files", "run_command":
			label := name + " failed"
			if name == "edit_file" && strings.HasPrefix(result.Content, "stale ") {
				label = "edit_file stale anchor"
			}
			t.add(label, fingerprint(filepath.Clean(arg.Path)))
		}
		return
	}
	if f := result.File; f != nil {
		path := fingerprint(f.Target)
		digest := hex.EncodeToString(f.Content[:16])
		prev, known := t.Files[path]
		switch {
		case name == "read_file":
			if known && prev.Digest != digest {
				t.add("read_file observed changed content", path+digest)
			} else if prev.Written {
				t.add("read_file matched written bytes", path+digest)
			}
		case f.Unchanged:
			t.add(name+" unchanged", path+digest)
		case name == "edit_file":
			t.add("edit_file changed content", path+digest)
		case name == "write_file":
			t.add("write_file completed", path+digest)
		}
		if t.Files == nil {
			t.Files = map[string]fileCheck{}
		}
		if known || len(t.Files) < 64 {
			t.Files[path] = fileCheck{digest, name != "read_file" && !f.Unchanged}
		}
	}
	if c := result.Command; c != nil && c.ID != "" {
		if name == "run_command" {
			method := "shell"
			if parts := strings.Fields(arg.Command); len(parts) > 0 {
				switch strings.ToLower(filepath.Base(strings.Trim(parts[0], `"'`))) {
				case "python", "python3", "python.exe", "py", "py.exe", "python3.exe":
					method = "python"
				}
			}
			if t.Jobs == nil {
				t.Jobs = map[string]commandCheck{}
			}
			t.Jobs[c.ID] = commandCheck{method, fingerprint(strings.TrimSpace(arg.Command))}
		} else if job, ok := t.Jobs[c.ID]; ok && c.Done {
			delete(t.Jobs, c.ID)
			label := fmt.Sprintf("%s exit %d", job.Method, c.ExitCode)
			if c.Failed {
				label += " (command error)"
			}
			t.add(label, job.Key)
		}
	}
}

func (s *Session) proposeValue(text string) (string, error) {
	text = strings.TrimSpace(text)
	if s.Execution == nil || len(s.Execution.Steps) == 0 {
		return "", errors.New("propose_value requires observed work in the current task. Skip it without execution evidence")
	}
	if text == "" || len(text) > 512 {
		return "", errors.New("propose_value requires a short conditional principle within 512 UTF-8 bytes")
	}
	s.Execution.Proposal = text
	return "Candidate noted for idle review only. Not adopted. Do not save it as a user preference.", nil
}

func (t *executionTrace) review() *executionReview {
	if t == nil || len(t.Steps) == 0 {
		return nil
	}
	var labels, keys []string
	for _, step := range t.Steps {
		labels = append(labels, step.Label)
		keys = append(keys, step.Key+" "+step.Label)
	}
	// Repeating a retry or rewording a suggestion is not another incident.
	slices.Sort(keys)
	return &executionReview{Summary: strings.Join(labels, " → "), ID: fingerprint(strings.Join(slices.Compact(keys), "\n")), Proposal: t.Proposal}
}
