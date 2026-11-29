//go:build windows

package task

import (
	"os/exec"
	"strconv"
	"syscall"
)

const createNoWindow uint32 = 0x08000000

func hideSubprocessWindow(cmd *exec.Cmd) {
	if cmd == nil {
		return
	}
	attr := &syscall.SysProcAttr{}
	if cmd.SysProcAttr != nil {
		*attr = *cmd.SysProcAttr
	}
	attr.HideWindow = true
	attr.CreationFlags |= createNoWindow
	cmd.SysProcAttr = attr
}

func configureShellCmd(cmd *exec.Cmd) {
	hideSubprocessWindow(cmd)
}

func killProcessTree(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	kill := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid))
	hideSubprocessWindow(kill)
	_ = kill.Run()
	_ = cmd.Process.Kill()
}
