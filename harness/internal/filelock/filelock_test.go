package filelock

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// heldFor is how long a test watches a waiter that must not get the lock.
const heldFor = 100 * time.Millisecond

// open opens the file at path for a lock of its own.
func open(t *testing.T, path string) *os.File {
	t.Helper()
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	return f
}

func TestAcquireMakesTheLockFileAndLeavesIt(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), ".some.lock")
	for range 2 {
		release, err := Acquire(path, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		release()
		info, err := os.Stat(path)
		if err != nil {
			t.Fatalf("the lock file is gone after the release: %v", err)
		}
		if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
			t.Errorf("lock file mode = %v, want 0600", info.Mode().Perm())
		}
	}
}

// Acquire makes no directory, and its error keeps the cause.
func TestAcquireReportsALockFileItCannotOpen(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "missing", ".some.lock")
	release, err := Acquire(path, 0o600)
	if release != nil || !errors.Is(err, fs.ErrNotExist) || !strings.HasPrefix(err.Error(), "open lock: open "+path) {
		t.Errorf("Acquire = %v, want an open error that is ErrNotExist", err)
	}
}

func TestAcquireLetsOneHolderInAtATime(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), ".some.lock")
	var (
		wg     sync.WaitGroup
		inside atomic.Int32
	)
	for range 8 {
		wg.Go(func() {
			for range 5 {
				release, err := Acquire(path, 0o600)
				if err != nil {
					t.Error(err)
					return
				}
				if n := inside.Add(1); n != 1 {
					t.Errorf("%d holders at once", n)
				}
				time.Sleep(time.Millisecond)
				inside.Add(-1)
				release()
			}
		})
	}
	wg.Wait()
}

func TestLockWaitsForTheUnlockOfAnotherOpening(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), ".some.lock")
	first, second := open(t, path), open(t, path)
	if err := Lock(first); err != nil {
		t.Fatal(err)
	}
	locked := make(chan error, 1)
	go func() { locked <- Lock(second) }()
	select {
	case err := <-locked:
		t.Fatalf("the second Lock returned %v while the first was held", err)
	case <-time.After(heldFor):
	}
	if err := Unlock(first); err != nil {
		t.Fatal(err)
	}
	if err := <-locked; err != nil {
		t.Fatal(err)
	}
	if err := Unlock(second); err != nil {
		t.Error(err)
	}
}

func TestLockReportsAClosedFile(t *testing.T) {
	t.Parallel()
	f := open(t, filepath.Join(t.TempDir(), ".some.lock"))
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if err := Lock(f); err == nil {
		t.Error("Lock of a closed file gave no error")
	}
}
