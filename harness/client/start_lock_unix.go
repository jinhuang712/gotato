//go:build unix

package client

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
)

const (
	startLockFile    = "start.lock"
	startLockPoll    = 25 * time.Millisecond
	startLockTimeout = 15 * time.Second
)

// acquireStartLock serializes Daemon cold-start attempts across processes
// sharing runDir, honoring ctx cancellation and bounding waits even when
// redial uses context.WithoutCancel.
//
// [CONCURRENCY] the lock file stays in place so concurrent waiters serialize on the same inode.
func acquireStartLock(ctx context.Context, runDir string) (func(), error) {
	if err := os.MkdirAll(runDir, contract.RunDirMode); err != nil {
		return nil, fmt.Errorf("client: create the run directory %s: %w", runDir, err)
	}
	path := filepath.Join(runDir, startLockFile)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, logFileMode)
	if err != nil {
		return nil, fmt.Errorf("client: open start lock %s: %w", path, err)
	}
	lockCtx, cancel := context.WithTimeout(ctx, startLockTimeout)
	defer cancel()
	if err := waitStartLock(lockCtx, f); err != nil {
		_ = f.Close()
		return nil, err
	}
	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		_ = f.Close()
	}, nil
}

func waitStartLock(ctx context.Context, f *os.File) error {
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EAGAIN) {
			return fmt.Errorf("client: lock daemon start: %w", err)
		}
		timer := time.NewTimer(startLockPoll)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}
