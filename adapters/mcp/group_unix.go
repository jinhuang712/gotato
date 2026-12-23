//go:build unix

package mcp

import (
	"errors"
	"os/exec"
	"syscall"
	"time"
)

const (
	// groupGrace is how long what a server started has between SIGTERM and SIGKILL.
	groupGrace = 2 * time.Second
	// groupPoll is how often we look whether it is gone.
	groupPoll = 25 * time.Millisecond
)

// ownGroup has cmd start as the leader of a process group of its own, unless
// the host set how it starts, and reports whether it does.
func ownGroup(cmd *exec.Cmd) bool {
	if cmd.SysProcAttr != nil {
		return false
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return true
}

// endGroup ends what is left of the process group that pid led: SIGTERM, then
// SIGKILL after groupGrace. The number of a group is not given again while a
// process is in it.
func endGroup(pid int) {
	err := syscall.Kill(-pid, syscall.SIGTERM)
	for end := time.Now().Add(groupGrace); time.Now().Before(end); err = syscall.Kill(-pid, 0) {
		if errors.Is(err, syscall.ESRCH) {
			return
		}
		time.Sleep(groupPoll)
	}
	_ = syscall.Kill(-pid, syscall.SIGKILL)
}
