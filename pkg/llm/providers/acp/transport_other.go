//go:build !windows

package acp

import "os/exec"

func configureCommand(*exec.Cmd) {}
