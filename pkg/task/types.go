// Package task implements Q3 shell, Loom, MCP and browser tools.
package task

import (
	"context"

	"github.com/snowmerak/q/v3/pkg/domain"
)

type RiskClass string

const (
	RiskRead     RiskClass = "read"
	RiskWrite    RiskClass = "write"
	RiskExec     RiskClass = "exec"
	RiskExternal RiskClass = "external"
)

type ToolOutput struct {
	Content    string
	IsError    bool
	ArtifactID string
	// Host observations are independent of model-visible text and Loom spill.
	Command *CommandObservation `json:"-"`
}

type CommandObservation struct {
	ID       string
	Done     bool
	ExitCode int
	Failed   bool
}

type CallContext struct {
	SessionID    string
	TurnID       string
	AllowedRoots []string
	WorkDir      string
	DataDir      string
}

type ToolSpec struct {
	Name        string
	Description string
	Source      domain.ToolSource
	Risk        RiskClass
	Parameters  map[string]any
	Handler     func(ctx context.Context, call CallContext, argsJSON string) (ToolOutput, error)
}
