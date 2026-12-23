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

func TestHoldWaitsForTheReleaseOfAnotherOpening(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), ".some.lock")
	first, second := open(t, path), open(t, path)
	releaseFirst, err := Hold(first)
	if err != nil {
		t.Fatal(err)
	}
	type held struct {
		release func()
		err     error
	}
	locked := make(chan held, 1)
	go func() {
		release, err := Hold(second)
		locked <- held{release, err}
	}()
	select {
	case got := <-locked:
		t.Fatalf("the second Hold returned %v while the first was held", got.err)
	case <-time.After(heldFor):
	}
	releaseFirst()
	got := <-locked
	if got.err != nil {
		t.Fatal(got.err)
	}
	got.release()
}

func TestHoldReportsAClosedFile(t *testing.T) {
	t.Parallel()
	f := open(t, filepath.Join(t.TempDir(), ".some.lock"))
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := Hold(f); err == nil {
		t.Error("Hold of a closed file gave no error")
	}
}

func TestTryAcquireDoesNotWait(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), ".some.lock")
	first, err := TryAcquire(path, 0o600)
	if first == nil || err != nil {
		t.Fatalf("TryAcquire of a free lock = held %t, %v", first != nil, err)
	}
	if second, err := TryAcquire(path, 0o600); second != nil || err != nil {
		t.Errorf("TryAcquire of a held lock = held %t, %v, want neither", second != nil, err)
	}
	first()
	again, err := TryAcquire(path, 0o600)
	if again == nil || err != nil {
		t.Fatalf("TryAcquire after the release = held %t, %v", again != nil, err)
	}
	again()
	if held, err := TryAcquire(filepath.Join(t.TempDir(), "missing", ".some.lock"), 0o600); held != nil || !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("TryAcquire in a missing folder = held %t, %v, want ErrNotExist", held != nil, err)
	}
}
