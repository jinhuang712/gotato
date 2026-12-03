//go:build unix

package sandbox

import (
	"syscall"
	"time"
)

// groupAttr starts a command as the leader of a process group of its own,
// so stopGroup reaches every process it starts.
func groupAttr() *syscall.SysProcAttr { return &syscall.SysProcAttr{Setpgid: true} }

// stopGroup ends the process group pid leads: SIGTERM, then SIGKILL after
// killGrace if done is still open. It returns once done is closed.
func stopGroup(pid int, done <-chan struct{}) {
	// [LIVENESS] the whole group is signaled, so a child the command started does not outlive it.
	_ = syscall.Kill(-pid, syscall.SIGTERM)
	select {
	case <-done:
		return
	case <-time.After(killGrace):
	}
	// [LIVENESS] a group that ignores SIGTERM is killed.
	_ = syscall.Kill(-pid, syscall.SIGKILL)
	<-done
}
