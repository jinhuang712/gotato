//go:build unix

package program

import (
	"os/exec"
	"syscall"
)

// leadGroup makes cmd start as the leader of a process group of its own.
func leadGroup(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }

// killGroup kills every process left in the group that pid led.
func killGroup(pid int) { _ = syscall.Kill(-pid, syscall.SIGKILL) }
