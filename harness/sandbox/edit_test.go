package sandbox

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

const editOriginal = "alpha\nbeta\ngamma\nbeta\ndelta\n"

// An edit replaces old_text where it is found once, keeps the mode, and the
// result counts the changed lines.
func TestEditApplies(t *testing.T) {
	t.Parallel()
	s, ws := newTestSandbox(t)
	path := filepath.Join(ws, "f.txt")
	writeFile(t, path, editOriginal)
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	r := call(t, s, contract.ToolEdit, contract.EditArgs{Path: "f.txt", OldText: "delta\n", NewText: "delta\nepsilon\n"})
	wantStatus(t, r, models.ToolResultStatusOK)
	if got := textOf(r); got != "Edited f.txt (+1 -0)" {
		t.Fatalf("text = %q", got)
	}
	if got := readFile(t, path); got != "alpha\nbeta\ngamma\nbeta\ndelta\nepsilon\n" {
		t.Fatalf("content = %q", got)
	}
	if r.Metadata[contract.MetaAdded] != "1" || r.Metadata[contract.MetaRemoved] != "0" || r.Metadata[contract.MetaPath] != path {
		t.Fatalf("metadata = %v", r.Metadata)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v, %v", info.Mode(), err)
	}
}

// With replace_all an edit replaces every place old_text is found, and the
// result says how many.
func TestEditReplacesAll(t *testing.T) {
	t.Parallel()
	s, ws := newTestSandbox(t)
	path := filepath.Join(ws, "f.txt")
	writeFile(t, path, editOriginal)
	r := call(t, s, contract.ToolEdit, contract.EditArgs{Path: "f.txt", OldText: "beta", NewText: "BETA", ReplaceAll: true})
	wantStatus(t, r, models.ToolResultStatusOK)
	if got := textOf(r); got != "Edited f.txt at 2 places (+2 -2)" {
		t.Fatalf("text = %q", got)
	}
	if got := readFile(t, path); got != "alpha\nBETA\ngamma\nBETA\ndelta\n" {
		t.Fatalf("content = %q", got)
	}
}

// An edit that replaces more than half the lines of a file says so, and
// names write; one that replaces half or less says nothing more.
func TestEditNotesALargeChange(t *testing.T) {
	t.Parallel()
	s, ws := newTestSandbox(t)
	path := filepath.Join(ws, "f.txt")
	writeFile(t, path, editOriginal)
	r := call(t, s, contract.ToolEdit, contract.EditArgs{Path: "f.txt", OldText: "alpha\nbeta\ngamma\n", NewText: "one\ntwo\nthree\n"})
	wantStatus(t, r, models.ToolResultStatusOK)
	wantContains(t, r, "This edit replaced 3 of the 5 lines of f.txt. When most of a file changes, write sends the new file once")

	r = call(t, s, contract.ToolEdit, contract.EditArgs{Path: "f.txt", OldText: "one\ntwo\n", NewText: "1\n2\n"})
	if got := textOf(r); strings.Contains(got, "\n") {
		t.Fatalf("an edit of 2 lines of 5 has a note: %q", got)
	}
}

// Every refusal is a failed result that says what to give, and leaves the
// file untouched.
func TestEditRefusals(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		args contract.EditArgs
		want string
	}{
		{"empty", contract.EditArgs{OldText: "", NewText: "x"}, "old_text is empty"},
		{"not found", contract.EditArgs{OldText: "zeta", NewText: "x"}, "exactly, with its whitespace"},
		{"many", contract.EditArgs{OldText: "beta", NewText: "x"}, "found 2 times in f.txt. Add surrounding lines so it is found once, or set replace_all"},
		{"no change", contract.EditArgs{OldText: "gamma", NewText: "gamma"}, "This edit changes nothing"},
		{"no change to all", contract.EditArgs{OldText: "beta", NewText: "beta", ReplaceAll: true}, "This edit changes nothing"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s, ws := newTestSandbox(t)
			path := filepath.Join(ws, "f.txt")
			writeFile(t, path, editOriginal)
			c.args.Path = "f.txt"
			r := call(t, s, contract.ToolEdit, c.args)
			wantStatus(t, r, models.ToolResultStatusFailed)
			wantContains(t, r, c.want)
			if readFile(t, path) != editOriginal {
				t.Fatal("refused edit changed the file")
			}
		})
	}
}

// An edit of a missing file is refused, and one of a file outside the
// workspace is applied.
func TestEditMissingAndOutside(t *testing.T) {
	t.Parallel()
	s, _ := newTestSandbox(t)
	r := call(t, s, contract.ToolEdit, contract.EditArgs{Path: "nope.txt", OldText: "a", NewText: "b"})
	wantStatus(t, r, models.ToolResultStatusFailed)
	wantContains(t, r, "not found")

	outside := filepath.Join(t.TempDir(), "o.txt")
	writeFile(t, outside, "a\nb\n")
	r = call(t, s, contract.ToolEdit, contract.EditArgs{Path: outside, OldText: "a", NewText: "c"})
	wantStatus(t, r, models.ToolResultStatusOK)
	wantContains(t, r, "Edited "+outside)
	if readFile(t, outside) != "c\nb\n" {
		t.Fatal("outside file not changed")
	}
}
