package sandbox

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// A write creates missing directories and reports a new file.
func TestWriteCreates(t *testing.T) {
	t.Parallel()
	s, ws := newTestSandbox(t)
	r := call(t, s, contract.ToolWrite, contract.WriteArgs{Path: "a/b/c.txt", Content: "one\ntwo\n"})
	wantStatus(t, r, models.ToolResultStatusOK)
	if got := textOf(r); got != "Wrote a/b/c.txt (+2 -0)" {
		t.Fatalf("text = %q", got)
	}
	path := filepath.Join(ws, "a", "b", "c.txt")
	if readFile(t, path) != "one\ntwo\n" {
		t.Fatal("content not written")
	}
	want := map[string]string{contract.MetaPath: path, contract.MetaAdded: "2", contract.MetaRemoved: "0", contract.MetaCreated: "true"}
	for k, v := range want {
		if r.Metadata[k] != v {
			t.Fatalf("metadata[%s] = %q, want %q (%v)", k, r.Metadata[k], v, r.Metadata)
		}
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o644 {
		t.Fatalf("mode = %v, %v", info.Mode(), err)
	}
}

// A write over a file keeps its mode and counts the changed lines; one that
// keeps more than half the lines says so, and names edit.
func TestWriteReplacesKeepingMode(t *testing.T) {
	t.Parallel()
	s, ws := newTestSandbox(t)
	path := filepath.Join(ws, "run.sh")
	writeFile(t, path, "a\nb\nc\n")
	if err := os.Chmod(path, 0o755); err != nil {
		t.Fatal(err)
	}
	r := call(t, s, contract.ToolWrite, contract.WriteArgs{Path: path, Content: "a\nB\nc\nd\n"})
	if got := textOf(r); got != "Wrote run.sh (+2 -1)\nThis write kept 2 of the 3 lines of run.sh. When most of a file stays, edit sends only the lines that change." {
		t.Fatalf("text = %q", got)
	}
	if _, ok := r.Metadata[contract.MetaCreated]; ok {
		t.Fatal("created set on a replace")
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o755 {
		t.Fatalf("mode = %v, %v", info.Mode(), err)
	}
}

func TestWriteEditSuggestion(t *testing.T) {
	t.Parallel()
	s, ws := newTestSandbox(t)
	const path = "draft.txt"
	for _, tc := range []struct {
		name string
		old  string
		new  string
		want bool
	}{
		{"large expansion", strings.Repeat("keep\n", 6) + strings.Repeat("old\n", 4), strings.Repeat("keep\n", 6) + strings.Repeat("new\n", 64), false},
		{"single replacement", strings.Repeat("keep\n", 19) + "old\n", strings.Repeat("keep\n", 19) + "new\n", true},
		{"half retained", "keep\nold\n", "keep\nnew\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writeFile(t, filepath.Join(ws, path), tc.old)
			r := call(t, s, contract.ToolWrite, contract.WriteArgs{Path: path, Content: tc.new})
			wantStatus(t, r, models.ToolResultStatusOK)
			if got := textOf(r); strings.Contains(got, "edit sends") != tc.want {
				t.Errorf("write result = %q, want edit suggestion %t", got, tc.want)
			}
		})
	}
}

// A write with append adds its content after the last byte of the file, says
// so with no note, and creates a missing file.
func TestWriteAppends(t *testing.T) {
	t.Parallel()
	s, ws := newTestSandbox(t)
	path := filepath.Join(ws, "notes.md")
	writeFile(t, path, "a\nb\nc\n")
	r := call(t, s, contract.ToolWrite, contract.WriteArgs{Path: "notes.md", Content: "d\n", Append: true})
	wantStatus(t, r, models.ToolResultStatusOK)
	if got := textOf(r); got != "Appended to notes.md (+1 -0)" {
		t.Fatalf("text = %q", got)
	}
	if got := readFile(t, path); got != "a\nb\nc\nd\n" {
		t.Fatalf("content = %q", got)
	}

	r = call(t, s, contract.ToolWrite, contract.WriteArgs{Path: "new.md", Content: "first\n", Append: true})
	wantStatus(t, r, models.ToolResultStatusOK)
	if r.Metadata[contract.MetaCreated] != "true" || readFile(t, filepath.Join(ws, "new.md")) != "first\n" {
		t.Fatalf("metadata = %v", r.Metadata)
	}
}

// A write outside the workspace, by an absolute path, a relative path that
// leaves it, or a symbolic link, succeeds and reports the absolute path.
func TestWriteAnywhere(t *testing.T) {
	t.Parallel()
	s, ws := newTestSandbox(t)
	outside := realDir(t)
	if err := os.Symlink(outside, filepath.Join(ws, "escape")); err != nil {
		t.Fatal(err)
	}
	relative, err := filepath.Rel(ws, filepath.Join(outside, "rel.txt"))
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct{ path, file string }{
		{filepath.Join(outside, "x.txt"), filepath.Join(outside, "x.txt")},
		{relative, filepath.Join(outside, "rel.txt")},
		{"escape/y.txt", filepath.Join(outside, "y.txt")},
		{"escape/new/z.txt", filepath.Join(outside, "new", "z.txt")},
	}
	for _, c := range cases {
		r := call(t, s, contract.ToolWrite, contract.WriteArgs{Path: c.path, Content: "x\n"})
		wantStatus(t, r, models.ToolResultStatusOK)
		if readFile(t, c.file) != "x\n" {
			t.Errorf("%s not written", c.file)
		}
	}
	r := call(t, s, contract.ToolWrite, contract.WriteArgs{Path: filepath.Join(outside, "abs.txt"), Content: "x\n"})
	if got, want := textOf(r), "Wrote "+filepath.Join(outside, "abs.txt")+" (+1 -0)"; got != want {
		t.Errorf("text = %q, want %q", got, want)
	}
	if got := r.Metadata[contract.MetaPath]; got != filepath.Join(outside, "abs.txt") {
		t.Errorf("path = %q", got)
	}
	if entries, err := os.ReadDir(ws); err != nil || len(entries) != 1 {
		t.Errorf("the workspace holds %v, %v, want only the link", entries, err)
	}
}

// A link inside the workspace to a file inside it is written through.
func TestWriteThroughLinkInside(t *testing.T) {
	t.Parallel()
	s, ws := newTestSandbox(t)
	target := filepath.Join(ws, "real.txt")
	writeFile(t, target, "old\n")
	if err := os.Symlink(target, filepath.Join(ws, "link.txt")); err != nil {
		t.Fatal(err)
	}
	r := call(t, s, contract.ToolWrite, contract.WriteArgs{Path: "link.txt", Content: "new\n"})
	wantStatus(t, r, models.ToolResultStatusOK)
	if readFile(t, target) != "new\n" {
		t.Fatal("target not written")
	}
	if info, err := os.Lstat(filepath.Join(ws, "link.txt")); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatal("link replaced")
	}
}

// A write that does not append needs nothing of the file it replaces, so one
// too large to hold is replaced like any other. Nobody counted its lines, and
// the result says no counts.
func TestWriteReplacesAFileTooLargeToHold(t *testing.T) {
	t.Parallel()
	s, ws := newTestSandbox(t)
	path := filepath.Join(ws, "big.log")
	writeFile(t, path, "first\n")
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(path, maxFileBytes+1); err != nil {
		t.Fatal(err)
	}
	r := call(t, s, contract.ToolWrite, contract.WriteArgs{Path: "big.log", Content: "x\n"})
	wantStatus(t, r, models.ToolResultStatusOK)
	if got := textOf(r); got != "Wrote big.log" {
		t.Errorf("text = %q", got)
	}
	if got := readFile(t, path); got != "x\n" {
		t.Errorf("the file holds %d bytes", len(got))
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, %v", info.Mode(), err)
	}
	for _, key := range []string{contract.MetaAdded, contract.MetaRemoved, contract.MetaCreated} {
		if got, ok := r.Metadata[key]; ok {
			t.Errorf("metadata[%s] = %q, want none", key, got)
		}
	}
}
