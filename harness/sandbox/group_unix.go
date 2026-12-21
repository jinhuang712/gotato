//go:build unix

package sandbox

import (
	"errors"
	"syscall"
	"time"
)

// groupPollInterval is how often we check whether a process group whose leader
// exited still holds live descendant processes.
const groupPollInterval = 25 * time.Millisecond

// groupAttr starts a command as the leader of a process group of its own,
// so stopGroup reaches every process it starts.
func groupAttr() *syscall.SysProcAttr { return &syscall.SysProcAttr{Setpgid: true} }

// groupAlive reports whether any process still belongs to process group pid.
// POSIX guarantees pgid cannot be reused while any member remains in the group.
func groupAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	return !errors.Is(syscall.Kill(-pid, 0), syscall.ESRCH)
}

// waitGroupGone waits until no process remains in process group pid, or until
// stop is closed (if non-nil). It returns true once the group is empty.
func waitGroupGone(pid int, stop <-chan struct{}) bool {
	if !groupAlive(pid) {
		return true
	}
	tick := time.NewTicker(groupPollInterval)
	defer tick.Stop()
	for {
		select {
		case <-stop:
			return !groupAlive(pid)
		case <-tick.C:
			if !groupAlive(pid) {
				return true
			}
		}
	}
}

// stopGroup ends every process in the group pid leads: SIGTERM, then SIGKILL
// after killGrace if either done is still open or any descendant remains in the
// process group. It returns once done is closed and the group has emptied (or
// after a bounded wait past SIGKILL so an unkillable process cannot hang Close).
func stopGroup(pid int, done <-chan struct{}) {
	// [LIVENESS] the whole group is signaled, so a child the command started does not outlive it.
	_ = syscall.Kill(-pid, syscall.SIGTERM)
	deadline := time.NewTimer(killGrace)
	defer deadline.Stop()
	if waitDoneAndGroup(pid, done, deadline.C) {
		return
	}
	// [LIVENESS] a group or descendant that ignores SIGTERM is killed.
	_ = syscall.Kill(-pid, syscall.SIGKILL)
	drain := time.NewTimer(killGrace)
	defer drain.Stop()
	waitDoneAndGroup(pid, done, drain.C)
}

// waitDoneAndGroup waits until both done is closed and process group pid has
// no live members, or until deadline fires.
func waitDoneAndGroup(pid int, done <-chan struct{}, deadline <-chan time.Time) bool {
	select {
	case <-done:
	case <-deadline:
		return false
	}
	return waitGroupUntil(pid, deadline)
}

// waitGroupUntil polls until process group pid is empty or deadline fires.
func waitGroupUntil(pid int, deadline <-chan time.Time) bool {
	if !groupAlive(pid) {
		return true
	}
	tick := time.NewTicker(groupPollInterval)
	defer tick.Stop()
	for {
		select {
		case <-deadline:
			return !groupAlive(pid)
		case <-tick.C:
			if !groupAlive(pid) {
				return true
			}
		}
	}
}
