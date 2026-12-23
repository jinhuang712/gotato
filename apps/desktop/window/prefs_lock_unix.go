//go:build !windows

package window

import (
	"os"
	"syscall"
)

func lockPrefs(f *os.File) error {
	return syscall.Flock(int(f.Fd()), syscall.LOCK_EX)
}
