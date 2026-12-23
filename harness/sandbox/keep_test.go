package sandbox

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Equal content is one file, whose name says its kind and type, and a kind no
// eviction knows is refused.
func TestKeepNamesAFileByItsContent(t *testing.T) {
	s, _ := newTestSandbox(t)
	first, err := s.Keep(t.Context(), testSession, "page", ".md", []byte("# A page\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, first); got != "# A page\n" || !keptName.MatchString(filepath.Base(first)) {
		t.Errorf("%s holds %q", first, got)
	}
	again, err := s.Keep(t.Context(), testSession, "page", ".md", []byte("# A page\n"))
	if err != nil || again != first {
		t.Errorf("the same page is kept at %s, %v, want %s", again, err, first)
	}
	for _, bad := range [][2]string{{"notes", ".md"}, {"page", "../x"}, {"page", "md"}} {
		if ref, err := s.Keep(t.Context(), testSession, bad[0], bad[1], nil); err == nil {
			t.Errorf("Keep of %q with %q gave %s", bad[0], bad[1], ref)
		}
	}
}

// A file the Agent named like an output, but not as one is named, is its own.
func TestEvictionLeavesWhatTheAgentWrote(t *testing.T) {
	dir := t.TempDir()
	mine := filepath.Join(dir, "output-build.log")
	writeFile(t, mine, "0123456789")
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(mine, old, old); err != nil {
		t.Fatal(err)
	}
	k := keeper{dir: dir, budget: 1}
	first, err := k.keep(nameKept(keptOutput, []byte("12345678"), ".log"), []byte("first"))
	if err != nil {
		t.Fatal(err)
	}
	second, err := k.keep(nameKept(keptOutput, []byte("abcdefgh"), ".log"), []byte("second"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(first); !os.IsNotExist(err) {
		t.Errorf("the older output is still there: %v", err)
	}
	for _, path := range []string{mine, second} {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("an eviction took %s: %v", path, err)
		}
	}
}
