package sandbox

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

const editOriginal = "alpha\nbeta\ngamma\nbeta\ndelta\n"

// Several edits apply against the file as it was, and the result counts the
// changed lines.
func TestEditApplies(t *testing.T) {
	s, ws := newTestSandbox(t)
	path := filepath.Join(ws, "f.txt")
	writeFile(t, path, editOriginal)
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	r := call(t, s, contract.ToolEdit, contract.EditArgs{Path: "f.txt", Edits: []contract.Replacement{
		{OldText: "delta\n", NewText: "delta\nepsilon\n"},
		{OldText: "alpha", NewText: "ALPHA"},
	}})
	wantStatus(t, r, models.ToolResultStatusOK)
	if got := textOf(r); got != "Edited f.txt (+2 -1)" {
		t.Fatalf("text = %q", got)
	}
	if got := readFile(t, path); got != "ALPHA\nbeta\ngamma\nbeta\ndelta\nepsilon\n" {
		t.Fatalf("content = %q", got)
	}
	if r.Metadata[contract.MetaAdded] != "2" || r.Metadata[contract.MetaRemoved] != "1" || r.Metadata[contract.MetaPath] != path {
		t.Fatalf("metadata = %v", r.Metadata)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v, %v", info.Mode(), err)
	}
}

// One replacement needs no list: old_text and new_text beside the path are
// one edit, and they apply together with a list when both are given.
func TestEditTakesOneReplacementWithoutAList(t *testing.T) {
	s, ws := newTestSandbox(t)
	path := filepath.Join(ws, "f.txt")
	writeFile(t, path, editOriginal)
	r := call(t, s, contract.ToolEdit, contract.EditArgs{Path: "f.txt", OldText: "alpha", NewText: "ALPHA"})
	wantStatus(t, r, models.ToolResultStatusOK)
	if got := readFile(t, path); got != "ALPHA\nbeta\ngamma\nbeta\ndelta\n" {
		t.Fatalf("content = %q", got)
	}
	r = call(t, s, contract.ToolEdit, contract.EditArgs{Path: "f.txt", OldText: "ALPHA", NewText: "one",
		Edits: []contract.Replacement{{OldText: "gamma", NewText: "three"}}})
	wantStatus(t, r, models.ToolResultStatusOK)
	if got := readFile(t, path); got != "one\nbeta\nthree\nbeta\ndelta\n" {
		t.Fatalf("content = %q", got)
	}
	r = call(t, s, contract.ToolEdit, contract.EditArgs{Path: "f.txt"})
	wantStatus(t, r, models.ToolResultStatusFailed)
}

// Every refusal is a failed result naming the edit, and leaves the file
// untouched.
func TestEditRefusals(t *testing.T) {
	cases := []struct {
		name  string
		edits []contract.Replacement
		want  string
	}{
		{"none", nil, "No replacement given"},
		{"empty", []contract.Replacement{{OldText: "alpha", NewText: "A"}, {OldText: "", NewText: "x"}}, "Edit 2: old_text is empty"},
		{"not found", []contract.Replacement{{OldText: "zeta", NewText: "x"}}, "exactly, with its whitespace"},
		{"many", []contract.Replacement{{OldText: "beta", NewText: "x"}}, "found 2 times"},
		{"overlap", []contract.Replacement{{OldText: "alpha\nbeta", NewText: "x"}, {OldText: "a\nbeta\ng", NewText: "y"}}, "Edits 1 and 2 overlap"},
		{"no change", []contract.Replacement{{OldText: "gamma", NewText: "gamma"}}, "Edit 1 changes nothing"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s, ws := newTestSandbox(t)
			path := filepath.Join(ws, "f.txt")
			writeFile(t, path, editOriginal)
			r := call(t, s, contract.ToolEdit, contract.EditArgs{Path: "f.txt", Edits: c.edits})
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
	s, _ := newTestSandbox(t)
	r := call(t, s, contract.ToolEdit, contract.EditArgs{Path: "nope.txt", Edits: []contract.Replacement{{OldText: "a", NewText: "b"}}})
	wantStatus(t, r, models.ToolResultStatusFailed)
	wantContains(t, r, "not found")

	outside := filepath.Join(t.TempDir(), "o.txt")
	writeFile(t, outside, "a\n")
	r = call(t, s, contract.ToolEdit, contract.EditArgs{Path: outside, Edits: []contract.Replacement{{OldText: "a", NewText: "b"}}})
	wantStatus(t, r, models.ToolResultStatusOK)
	wantContains(t, r, "Edited "+outside)
	if readFile(t, outside) != "b\n" {
		t.Fatal("outside file not changed")
	}
}
