//go:build unix

package client

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
)

const (
	startLockFile     = "start.lock"
	startLockPoll     = 25 * time.Millisecond
	startLockTimeout  = 15 * time.Second
	startLockMaxBytes = 1024
	// maxPendingAge bounds trusting a recorded PID in start.lock against PID
	// reuse after a stale crash, while covering slow boots past startTimeout.
	maxPendingAge = 5 * time.Minute
)

// startLock serializes Daemon cold-start attempts across processes sharing
// runDir and records the starting Daemon's PID so a second process still waits
// for it even if the launching process exits early.
type startLock struct {
	file *os.File
}

// acquireStartLock serializes Daemon cold-start attempts across processes
// sharing runDir, honoring ctx cancellation and bounding waits even when
// redial uses context.WithoutCancel.
//
// [CONCURRENCY] the lock file stays in place so concurrent waiters serialize on the same inode.
func acquireStartLock(ctx context.Context, runDir string) (*startLock, error) {
	return acquireStartLockWithin(ctx, runDir, startLockTimeout)
}

func acquireStartLockWithin(ctx context.Context, runDir string, timeout time.Duration) (*startLock, error) {
	if err := os.MkdirAll(runDir, contract.RunDirMode); err != nil {
		return nil, fmt.Errorf("client: create the run directory %s: %w", runDir, err)
	}
	path := filepath.Join(runDir, startLockFile)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, logFileMode)
	if err != nil {
		return nil, fmt.Errorf("client: open start lock %s: %w", path, err)
	}
	lockCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if err := waitStartLock(lockCtx, f); err != nil {
		_ = f.Close()
		if ctx.Err() == nil && errors.Is(lockCtx.Err(), context.DeadlineExceeded) {
			// Return a distinct error (not context.DeadlineExceeded) so the CLI does not exit 124 as if --timeout fired.
			return nil, errors.New("client: timed out waiting for daemon start lock")
		}
		return nil, err
	}
	return &startLock{file: f}, nil
}

func (l *startLock) release() {
	if l == nil || l.file == nil {
		return
	}
	_ = syscall.Flock(int(l.file.Fd()), syscall.LOCK_UN)
	_ = l.file.Close()
	l.file = nil
}

func (l *startLock) record(pid int, version string) {
	if l == nil || l.file == nil {
		return
	}
	if err := l.file.Truncate(0); err != nil {
		return
	}
	if _, err := l.file.Seek(0, io.SeekStart); err != nil {
		return
	}
	_, _ = fmt.Fprintf(l.file, "%d\n%s\n", pid, version)
	_ = l.file.Sync()
}

func (l *startLock) clear() {
	if l == nil || l.file == nil {
		return
	}
	_ = l.file.Truncate(0)
	_ = l.file.Sync()
}

// pending reports a live Daemon process recorded in the lock file whose launch
// is still within maxPendingAge, along with remaining time within startTimeout.
func (l *startLock) pending(version string) (pid int, remaining time.Duration, ok bool) {
	if l == nil || l.file == nil {
		return 0, 0, false
	}
	info, err := l.file.Stat()
	if err != nil || info.Size() == 0 {
		return 0, 0, false
	}
	elapsed := time.Since(info.ModTime())
	if elapsed > maxPendingAge {
		return 0, 0, false
	}
	if _, err := l.file.Seek(0, io.SeekStart); err != nil {
		return 0, 0, false
	}
	raw, err := io.ReadAll(io.LimitReader(l.file, startLockMaxBytes))
	if err != nil {
		return 0, 0, false
	}
	pid, ok = parsePendingStart(string(raw), version)
	if !ok {
		return 0, 0, false
	}
	return pid, max(0, startTimeout-elapsed), true
}

func parsePendingStart(raw, version string) (int, bool) {
	pidLine, verLine, _ := strings.Cut(raw, "\n")
	pid, err := strconv.Atoi(strings.TrimSpace(pidLine))
	if err != nil || !processAlive(pid) {
		return 0, false
	}
	if version != "" && strings.TrimSpace(verLine) != version {
		return 0, false
	}
	return pid, true
}

func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

func waitStartLock(ctx context.Context, f *os.File) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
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
