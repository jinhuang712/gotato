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
	release, err = Hold(f)
	if err != nil {
		return nil, fmt.Errorf("lock %s: %w", path, err)
	}
	return release, nil
}

// TryAcquire is Acquire for a caller that does not wait: with no error it returns
// no release when another opening of the file has the lock.
func TryAcquire(path string, mode os.FileMode) (release func(), err error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, mode)
	if err != nil {
		return nil, fmt.Errorf("open lock: %w", err)
	}
	taken, err := tryLock(f)
	if err != nil {
		err = fmt.Errorf("lock %s: %w", path, err)
	}
	if !taken {
		_ = f.Close()
		return nil, err
	}
	return releaseOf(f), nil
}

// Hold waits for the exclusive lock on f, which the caller opened, and takes f
// over: the returned function releases the lock and closes f, and so does a Hold
// that fails. The lock belongs to that opening of the file: another one waits,
// even in the same process.
func Hold(f *os.File) (release func(), err error) {
	if err := lock(f); err != nil {
		_ = f.Close()
		return nil, err
	}
	return releaseOf(f), nil
}

func releaseOf(f *os.File) func() {
	return func() {
		_ = unlock(f)
		_ = f.Close()
	}
}
