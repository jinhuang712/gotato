//go:build windows

package rules

import (
	"os"

	"golang.org/x/sys/windows"
)

const oNoFollow = 0

func isSymlinkOpenErr(error) bool { return false }

func flockExclusive(f *os.File) error {
	return windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK, 0, 1, 0, new(windows.Overlapped))
}

func flockUnlock(f *os.File) error {
	return windows.UnlockFileEx(windows.Handle(f.Fd()), 0, 1, 0, new(windows.Overlapped))
}
