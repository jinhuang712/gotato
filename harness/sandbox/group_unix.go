//go:build unix

package sandbox

import (
	"errors"
	"syscall"
	"time"
)

// groupPollInterval is the time between two looks at a process group whose
// leader exited.
const groupPollInterval = 25 * time.Millisecond

// groupAttr starts a command as the leader of a process group of its own,
// so stopGroup reaches every process it starts.
func groupAttr() *syscall.SysProcAttr { return &syscall.SysProcAttr{Setpgid: true} }

// groupAlive reports whether any process still belongs to process group pid.
// POSIX guarantees pgid cannot be reused while any member remains in the group.
func groupAlive(pid int) bool {
	// [SECURITY] kill reads a group of 0 as the Daemon's own.
	if pid <= 0 {
		return false
	}
	return !errors.Is(syscall.Kill(-pid, 0), syscall.ESRCH)
}

// waitGroupGone waits until no process remains in the process group pid leads,
// or until stop gives a value or is closed.
func waitGroupGone[T any](pid int, stop <-chan T) {
	tick := time.NewTicker(groupPollInterval)
	defer tick.Stop()
	for groupAlive(pid) {
		select {
		case <-stop:
			return
		case <-tick.C:
		}
	}
}

// stopGroup ends every process in the group pid leads. It returns once done is
// closed and the group is empty: after SIGTERM, or, when that takes longer than
// killGrace, after SIGKILL, for which it waits as long again and no longer.
func stopGroup(pid int, done <-chan struct{}) {
	// [LIVENESS] the whole group is signaled, so a child the command started does not outlive it.
	_ = syscall.Kill(-pid, syscall.SIGTERM)
	if endedInTime(pid, done) {
		return
	}
	// [LIVENESS] a group that ignores SIGTERM is killed, and one that cannot be killed does not hold Close.
	_ = syscall.Kill(-pid, syscall.SIGKILL)
	endedInTime(pid, done)
}

// endedInTime waits for killGrace at most, and reports whether done was closed
// and the group pid leads was empty by then.
func endedInTime(pid int, done <-chan struct{}) bool {
	deadline := time.NewTimer(killGrace)
	defer deadline.Stop()
	select {
	case <-done:
		waitGroupGone(pid, deadline.C)
		return !groupAlive(pid)
	case <-deadline.C:
		return false
	}
}

// stopHint returns the shell command that stops the process group pid leads.
func stopHint(pid string) string { return "kill -- -" + pid }
