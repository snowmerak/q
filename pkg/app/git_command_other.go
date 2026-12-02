//go:build !windows

package app

import "os/exec"

func configureGitCommand(*exec.Cmd) {}
