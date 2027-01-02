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
	Jobs     map[string]commandCheck `json:",omitempty"`
	Steps    []executionStep         `json:",omitempty"`
	Proposal string                  `json:",omitempty"`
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
	if result.Command == nil && !(name == "run_command" && result.IsError) {
		return
	}
	if s.Execution == nil {
		s.Execution = &executionTrace{}
	}
	t := s.Execution
	if result.IsError {
		t.add("run_command failed", fingerprint(strings.TrimSpace(arg.Command)))
		return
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
		}
		if job, ok := t.Jobs[c.ID]; ok && c.Done {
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
