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
	if !New(dir).RememberEnabled() {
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
	if mem.RememberEnabled() {
		t.Fatal("in-memory default should be false")
	}
	if _, err := mem.Set(contract.SetExperimental{Remember: &on}); err != nil || !mem.RememberEnabled() {
		t.Fatalf("in-memory Set(true) failed: err=%v enabled=%v", err, mem.RememberEnabled())
	}
}

// What is wrong with the file is told with its cause, also by the change that
// leaves it so.
func TestAProblemIsToldAfterAChangeToo(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, contract.ExperimentalFile)
	if err := os.WriteFile(path, []byte(`{"remember": "yes"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s := New(dir)
	state, err := s.Set(contract.SetExperimental{})
	if err != nil || len(state.Problems) != 1 || state.Problems[0].Path != path || !strings.HasPrefix(state.Problems[0].Why, "remember ") {
		t.Errorf("Set = %+v, %v, want the problem of the flag", state, err)
	}
	for text, want := range map[string]string{"{": "unexpected end", "null": "null"} {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := s.Get().Problems; len(got) != 1 || !strings.Contains(got[0].String(), want) {
			t.Errorf("the problems of %s are %q, want %q", text, got, want)
		}
	}
}

// A file in the middle of an edit turns nothing off: what it said last holds,
// beside the problem.
func TestAFlagStaysWhileTheFileIsEdited(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	s := New(dir)
	on := true
	if _, err := s.Set(contract.SetExperimental{Remember: &on}); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{`{"remember": `, `{"remember": "yes"}`} {
		if err := os.WriteFile(filepath.Join(dir, contract.ExperimentalFile), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if state := s.Get(); !state.Flags.Remember || len(state.Problems) != 1 {
			t.Errorf("with %s the state is %+v, want the flag on and one problem", text, state)
		}
	}
}
