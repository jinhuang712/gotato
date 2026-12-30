package sandbox

import (
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// Two Sessions that change one file at the same time both have their change in
// it, whichever path each names it by.
func TestTwoSessionsChangeOneFile(t *testing.T) {
	t.Parallel()
	s, ws := newTestSandbox(t)
	if err := os.Symlink("f", filepath.Join(ws, "link")); err != nil {
		t.Fatal(err)
	}
	for round := range 20 {
		writeFile(t, filepath.Join(ws, "f"), "one\ntwo\n")
		var both sync.WaitGroup
		for _, c := range []toolCall{
			{session: "s1", id: contract.ToolEdit, args: contract.EditArgs{Path: "f", OldText: "one", NewText: "ONE"}},
			{session: "s2", id: contract.ToolEdit, args: contract.EditArgs{Path: "link", OldText: "two", NewText: "TWO"}},
			{session: "s3", id: contract.ToolWrite, args: contract.WriteArgs{Path: "f", Content: "three\n", Append: true}},
		} {
			both.Go(func() {
				if r, err := callWith(t, s, c); err != nil || r.Status != models.ToolResultStatusOK {
					t.Errorf("round %d: %s = %q, %v", round, c.id, textOf(r), err)
				}
			})
		}
		both.Wait()
		if got := readFile(t, filepath.Join(ws, "f")); got != "ONE\nTWO\nthree\n" {
			t.Fatalf("round %d: the file holds %q", round, got)
		}
	}
}

// A file that a person or a command changed, made or removed while a tool worked
// on it stays as they left it, and the call says so.
func TestAFileThatChangedMeanwhileIsLeft(t *testing.T) {
	t.Parallel()
	s, ws := newTestSandbox(t)
	path := filepath.Join(ws, "f")
	for name, c := range map[string]struct {
		before    string
		meanwhile func() error
		left      string
	}{
		"changed": {before: "old\n", meanwhile: func() error { return os.WriteFile(path, []byte("new\n"), 0o644) }, left: "new\n"},
		"made":    {meanwhile: func() error { return os.WriteFile(path, []byte("made\n"), 0o644) }, left: "made\n"},
		"removed": {before: "old\n", meanwhile: func() error { return os.Remove(path) }},
	} {
		_ = os.Remove(path)
		if c.before != "" {
			writeFile(t, path, c.before)
		}
		_, failure := s.file(testSession, ws, "f").change(func(old string, _ error) (now, failure string) {
			if old != c.before {
				t.Errorf("%s: the edit is given %q", name, old)
			}
			if err := c.meanwhile(); err != nil {
				t.Fatal(err)
			}
			return "the tool's\n", ""
		})
		if want := "Cannot write f: the file changed meanwhile; read it again."; failure != want {
			t.Errorf("%s: failure = %q, want %q", name, failure, want)
		}
		if left, _ := os.ReadFile(path); string(left) != c.left {
			t.Errorf("%s: the file holds %q, want %q", name, left, c.left)
		}
		if entries, err := os.ReadDir(ws); err != nil || len(entries) > 1 {
			t.Errorf("%s: a temporary file is left: %v, %v", name, entries, err)
		}
	}
}

// A file the person made read-only is not changed.
func TestAReadOnlyFileIsNotChanged(t *testing.T) {
	t.Parallel()
	if os.Geteuid() == 0 {
		t.Skip("root writes every file")
	}
	s, ws := newTestSandbox(t)
	path := filepath.Join(ws, "ro")
	writeFile(t, path, "kept\n")
	if err := os.Chmod(path, 0o444); err != nil {
		t.Fatal(err)
	}
	for id, args := range map[string]any{
		contract.ToolWrite: contract.WriteArgs{Path: "ro", Content: "x\n"},
		contract.ToolEdit:  contract.EditArgs{Path: "ro", OldText: "kept", NewText: "x"},
	} {
		r := call(t, s, id, args)
		wantStatus(t, r, models.ToolResultStatusFailed)
		wantContains(t, r, "Cannot write ro: it is read-only.")
	}
	if got := readFile(t, path); got != "kept\n" {
		t.Errorf("the file holds %q", got)
	}
}

// A path in the home folder is written as a shell takes it, for every file tool.
func TestAPathInTheHomeFolder(t *testing.T) {
	home := realDir(t)
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	s, ws := newTestSandbox(t)
	wantStatus(t, call(t, s, contract.ToolWrite, contract.WriteArgs{Path: "~/sub/x.txt", Content: "words\n"}), models.ToolResultStatusOK)
	if got := readFile(t, filepath.Join(home, "sub", "x.txt")); got != "words\n" {
		t.Errorf("the file holds %q", got)
	}
	r := call(t, s, contract.ToolRead, contract.ReadArgs{Path: "~/sub/x.txt"})
	wantStatus(t, r, models.ToolResultStatusOK)
	if r.Metadata[contract.MetaPath] != filepath.Join(home, "sub", "x.txt") {
		t.Errorf("the path is %q", r.Metadata[contract.MetaPath])
	}
	wantContains(t, call(t, s, contract.ToolRead, contract.ReadArgs{Path: "~"}), home+" is a directory")
	for _, own := range []string{"./~/x.txt", "~x.txt"} {
		wantStatus(t, call(t, s, contract.ToolWrite, contract.WriteArgs{Path: own, Content: "words\n"}), models.ToolResultStatusOK)
		readFile(t, filepath.Join(ws, own))
	}
}

// A file too large to hold that changed while it was replaced stays as well:
// what it is tells that, and not its text.
func TestAFileTooLargeToHoldThatChangedMeanwhileIsLeft(t *testing.T) {
	t.Parallel()
	s, ws := newTestSandbox(t)
	path := filepath.Join(ws, "big.log")
	writeFile(t, path, "")
	if err := os.Truncate(path, maxFileBytes+1); err != nil {
		t.Fatal(err)
	}
	_, failure := s.file(testSession, ws, "big.log").change(func(string, error) (now, failure string) {
		writeFile(t, path, "new\n")
		return "the tool's\n", ""
	})
	if want := "Cannot write big.log: the file changed meanwhile; read it again."; failure != want {
		t.Errorf("failure = %q, want %q", failure, want)
	}
	if got := readFile(t, path); got != "new\n" {
		t.Errorf("the file holds %q", got)
	}
}
