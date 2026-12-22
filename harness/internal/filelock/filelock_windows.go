//go:build windows

package filelock

import (
	"os"

	"golang.org/x/sys/windows"
)

// Lock waits for the exclusive lock on f, which the caller opened. The lock
// belongs to that opening of the file: another one waits, even in the same
// process.
func Lock(f *os.File) error {
	return windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK, 0, 1, 0, new(windows.Overlapped))
}

// Unlock releases the lock Lock took on f.
func Unlock(f *os.File) error {
	return windows.UnlockFileEx(windows.Handle(f.Fd()), 0, 1, 0, new(windows.Overlapped))
}
