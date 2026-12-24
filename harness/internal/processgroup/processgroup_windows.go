//go:build windows

package processgroup

import (
	"os/exec"
	"strconv"
	"syscall"
)

// attributes start a command in a process group of its own, as a console counts
// one.
func attributes() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP}
}

// waitGone returns at once.
//
// [LIMITATION] Windows names a tree of processes by its first one, so once that exited nothing tells of those it left.
func waitGone(int) {}

// terminate is kill, since Windows gives a console command no signal it can end
// on cleanly.
func terminate(pid int) { kill(pid) }

// kill ends the process pid and every process it started.
func kill(pid int) { _ = exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(pid)).Run() }

// StopCommand is the command that stops the process pid and every process it
// started.
func StopCommand(pid int) string { return "taskkill /T /F /PID " + strconv.Itoa(pid) }
