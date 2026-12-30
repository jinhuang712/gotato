package store

import (
	"os"
	"syscall"
)

// barrierSync is F_BARRIERFSYNC of fcntl(2), which package syscall does not name.
const barrierSync = 85

// syncOrdered writes a file out so that nothing written after it reaches the
// disk before it. The syncDir that follows, which empties the drive's cache,
// makes both durable, so one write waits for the drive once and not twice.
func syncOrdered(file *os.File) error {
	if _, _, failed := syscall.Syscall(syscall.SYS_FCNTL, file.Fd(), barrierSync, 0); failed != 0 {
		// Only Apple's own file systems have it.
		return file.Sync()
	}
	return nil
}
