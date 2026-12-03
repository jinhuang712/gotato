//go:build unix

package daemon

import (
	"errors"
	"os"
	"syscall"
)

// alive reports whether a process of pid runs.
func alive(pid int) bool {
	if pid <= 0 {
		return false
	}
	process, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	err = process.Signal(syscall.Signal(0))
	return err == nil || errors.Is(err, syscall.EPERM)
}
