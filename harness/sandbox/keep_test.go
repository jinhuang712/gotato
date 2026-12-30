package sandbox

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Equal content is one file, whose name says its kind and type. An ending that
// tells no type is left out, and a kind no eviction knows is refused.
func TestKeepNamesAFileByItsContent(t *testing.T) {
	t.Parallel()
	s, _ := newTestSandbox(t)
	kept, err := s.Keep(t.Context(), testSession, "page", ".md", []byte("# A page\n"))
	if err != nil {
		t.Fatal(err)
	}
	first := kept.Ref
	if got := readFile(t, first); got != "# A page\n" || !keptName.MatchString(filepath.Base(first)) {
		t.Errorf("%s holds %q", first, got)
	}
	again, err := s.Keep(t.Context(), testSession, "page", ".md", []byte("# A page\n"))
	if err != nil || again != kept {
		t.Errorf("the same page is kept at %+v, %v, want %+v", again, err, kept)
	}
	for _, ending := range []string{"../x", "md", ".tar.gz/", ".much-too-long"} {
		odd, err := s.Keep(t.Context(), testSession, "page", ending, []byte("# A page\n"))
		if err != nil || odd.Ref+".md" != first {
			t.Errorf("with the ending %q the page is kept at %s, %v", ending, odd.Ref, err)
		}
	}
	if kept, err := s.Keep(t.Context(), testSession, "notes", ".md", nil); err == nil {
		t.Errorf("Keep of notes gave %s", kept.Ref)
	}
}

// A file the Agent named like an output, but not as one is named, is its own.
func TestEvictionLeavesWhatTheAgentWrote(t *testing.T) {
	t.Parallel()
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
	if _, err := os.Stat(first.Ref); !os.IsNotExist(err) {
		t.Errorf("the older output is still there: %v", err)
	}
	for _, path := range []string{mine, second.Ref} {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("an eviction took %s: %v", path, err)
		}
	}
}
