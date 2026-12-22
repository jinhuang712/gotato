// Package filelock takes exclusive advisory locks on files, so that processes
// sharing a directory change its files one at a time.
package filelock

import (
	"fmt"
	"os"
)

// Acquire opens the lock file at path, creating it with mode when it is
// missing, and waits for the exclusive lock on it. The returned function
// releases the lock and leaves the file.
//
// [CONCURRENCY] the lock file is never removed: a peer waiting on the removed file and one creating it anew would both hold the lock.
func Acquire(path string, mode os.FileMode) (release func(), err error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, mode)
	if err != nil {
		return nil, fmt.Errorf("open lock: %w", err)
	}
	if err := Lock(f); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("lock %s: %w", path, err)
	}
	return func() {
		_ = Unlock(f)
		_ = f.Close()
	}, nil
}
