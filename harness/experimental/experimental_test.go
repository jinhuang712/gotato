package experimental

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/filelock"
)

func TestStoreDefaultsPersistenceAndUnknownKeys(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	s := New(dir)

	if state := s.Get(); state.Flags.Remember || len(state.Problems) != 0 {
		t.Fatalf("default state = %+v, want remember=false with no problems", state)
	}

	// Preserve unknown keys written externally.
	path := filepath.Join(dir, contract.ExperimentalFile)
	if err := os.WriteFile(path, []byte("{\"future_flag\": true}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	on := true
	updated, err := s.Set(contract.SetExperimental{Remember: &on})
	if err != nil || !updated.Flags.Remember {
		t.Fatalf("Set(true) = %+v, err=%v", updated, err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"future_flag": true`) || !strings.Contains(string(raw), `"remember": true`) {
		t.Fatalf("experimental.json lost keys:\n%s", raw)
	}

	// Reload from a second Store instance sees the persisted value.
	if !New(dir).EnabledRemember() {
		t.Fatal("reloaded store did not see remember=true")
	}

	off := false
	if state, err := s.Set(contract.SetExperimental{Remember: &off}); err != nil || state.Flags.Remember {
		t.Fatalf("Set(false) = %+v, err=%v", state, err)
	}
}

func TestStoreReportsCorruptFileAndSupportsInMemoryMode(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, contract.ExperimentalFile), []byte("{bad"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := New(dir)
	state := s.Get()
	if state.Flags.Remember || len(state.Problems) == 0 {
		t.Fatalf("corrupt state = %+v, want remember=false and problem", state)
	}
	on := true
	if _, err := s.Set(contract.SetExperimental{Remember: &on}); err == nil {
		t.Fatal("Set on corrupt file should fail rather than silently overwrite")
	}

	mem := New("")
	if mem.EnabledRemember() {
		t.Fatal("in-memory default should be false")
	}
	if _, err := mem.Set(contract.SetExperimental{Remember: &on}); err != nil || !mem.EnabledRemember() {
		t.Fatalf("in-memory Set(true) failed: err=%v enabled=%v", err, mem.EnabledRemember())
	}
}

// A peer Daemon that holds .experimental.lock keeps a Set waiting until it
// lets go.
func TestSetWaitsForThePeerThatHoldsTheLock(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	lock := filepath.Join(dir, ".experimental.lock")
	release, err := filelock.Acquire(lock, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	on, done := true, make(chan error, 1)
	go func() {
		_, err := New(dir).Set(contract.SetExperimental{Remember: &on})
		done <- err
	}()
	select {
	case err := <-done:
		release()
		t.Fatalf("Set returned %v while a peer held the lock", err)
	case <-time.After(100 * time.Millisecond):
	}
	release()
	if err := <-done; err != nil || !New(dir).EnabledRemember() {
		t.Errorf("Set after the release: %v", err)
	}
}

func TestSetMakesAPrivateLockFileAndNamesTheOneItCannotOpen(t *testing.T) {
	t.Parallel()
	dir, on := filepath.Join(t.TempDir(), "made"), true
	lock := filepath.Join(dir, ".experimental.lock")
	if _, err := New(dir).Set(contract.SetExperimental{Remember: &on}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(lock)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("lock file mode = %v, want 0600", info.Mode().Perm())
	}

	blocked := t.TempDir()
	lock = filepath.Join(blocked, ".experimental.lock")
	if err := os.Mkdir(lock, 0o700); err != nil {
		t.Fatal(err)
	}
	_, err = New(blocked).Set(contract.SetExperimental{Remember: &on})
	if err == nil || !strings.HasPrefix(err.Error(), "experimental: open lock: open "+lock) {
		t.Errorf("Set with a directory for a lock file = %v", err)
	}
}
