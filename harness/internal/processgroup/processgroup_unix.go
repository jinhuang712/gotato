//go:build unix

package processgroup

import (
	"errors"
	"strconv"
	"syscall"
	"time"
)

// pollInterval is the time between two looks at a group whose first process
// exited.
const pollInterval = 25 * time.Millisecond

// attributes make a command the leader of a process group of its own.
func attributes() *syscall.SysProcAttr { return &syscall.SysProcAttr{Setpgid: true} }

// exists reports whether the system still knows the group pid leads. It does
// until somebody waited for the last process of it, and gives the number to no
// other group before.
func exists(pid int) bool { return !errors.Is(syscall.Kill(-pid, 0), syscall.ESRCH) }

func terminate(pid int) { _ = syscall.Kill(-pid, syscall.SIGTERM) }

func kill(pid int) { _ = syscall.Kill(-pid, syscall.SIGKILL) }

// StopCommand is the shell command that stops the group pid leads.
func StopCommand(pid int) string { return "kill -- -" + strconv.Itoa(pid) }
