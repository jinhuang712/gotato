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

// waitGone waits until no process is left in the group pid leads. The system
// gives the number to no other group while one is.
//
// [LIMITATION] a process that ended counts until its parent or the first process of the system waited for it, so in a container that starts the Daemon with no init an orphan stays.
func waitGone(pid int) {
	for !errors.Is(syscall.Kill(-pid, 0), syscall.ESRCH) {
		time.Sleep(pollInterval)
	}
}

func terminate(pid int) { _ = syscall.Kill(-pid, syscall.SIGTERM) }

func kill(pid int) { _ = syscall.Kill(-pid, syscall.SIGKILL) }

// StopCommand is the shell command that stops the group pid leads.
func StopCommand(pid int) string { return "kill -- -" + strconv.Itoa(pid) }
