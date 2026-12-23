package experimental

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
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
