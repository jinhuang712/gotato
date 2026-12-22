//go:build !windows

package filelock

import (
	"os"
	"syscall"
)

// Lock waits for the exclusive lock on f, which the caller opened. The lock
// belongs to that opening of the file: another one waits, even in the same
// process.
func Lock(f *os.File) error {
	return syscall.Flock(int(f.Fd()), syscall.LOCK_EX)
}

// Unlock releases the lock Lock took on f.
func Unlock(f *os.File) error {
	return syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
}
