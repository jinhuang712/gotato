//go:build windows

package sandbox

import (
	"os/exec"
	"strconv"
	"syscall"
	"time"
)

// groupAttr starts a command in a process group of its own, as a console
// counts one.
func groupAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP}
}

// waitGroupGone is a no-op on Windows, where cmd.Wait bounds the task lifecycle
// and taskkill /T terminates the process tree.
func waitGroupGone(int, <-chan struct{}) {}

// stopGroup ends the process pid and every process it started, with the
// system's taskkill, at once: Windows gives a console command no signal it
// can end on cleanly. It returns once done is closed or killGrace elapses.
func stopGroup(pid int, done <-chan struct{}) {
	// [LIVENESS] the whole tree is ended, so a child the command started does not outlive it.
	_ = exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(pid)).Run()
	drain := time.NewTimer(killGrace)
	defer drain.Stop()
	select {
	case <-done:
	case <-drain.C:
	}
}

// stopHint returns the command that stops the process pid and every process it
// started.
func stopHint(pid string) string { return "taskkill /T /F /PID " + pid }
