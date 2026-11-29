package sandbox

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/jinhuang712/gotato/apps/desktop/contract"
	"github.com/jinhuang712/gotato/gotato"
)

// A write creates missing directories and reports a new file.
func TestWriteCreates(t *testing.T) {
	s, ws := newTestSandbox(t)
	r := call(t, s, contract.ToolWrite, contract.WriteArgs{Path: "a/b/c.txt", Content: "one\ntwo\n"})
	wantStatus(t, r, gotato.ToolResultStatusOK)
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

// A write over a file keeps its mode and counts the changed lines.
func TestWriteReplacesKeepingMode(t *testing.T) {
	s, ws := newTestSandbox(t)
	path := filepath.Join(ws, "run.sh")
	writeFile(t, path, "a\nb\nc\n")
	if err := os.Chmod(path, 0o755); err != nil {
		t.Fatal(err)
	}
	r := call(t, s, contract.ToolWrite, contract.WriteArgs{Path: path, Content: "a\nB\nc\nd\n"})
	if got := textOf(r); got != "Wrote run.sh (+2 -1)" {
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

// A write outside the workspace, directly or through a symbolic link, is a
// failed result that names the workspace, and nothing is written.
func TestWriteRefusesOutsideWorkspace(t *testing.T) {
	s, ws := newTestSandbox(t)
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(ws, "escape")); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{filepath.Join(outside, "x.txt"), "../x.txt", "escape/x.txt", "escape/new/x.txt"} {
		r := call(t, s, contract.ToolWrite, contract.WriteArgs{Path: path, Content: "x"})
		wantStatus(t, r, gotato.ToolResultStatusFailed)
		wantContains(t, r, ws, "inside")
	}
	entries, err := os.ReadDir(outside)
	if err != nil || len(entries) != 0 {
		t.Fatalf("outside has %v, %v", entries, err)
	}
}

// A link inside the workspace to a file inside it is written through.
func TestWriteThroughLinkInside(t *testing.T) {
	s, ws := newTestSandbox(t)
	target := filepath.Join(ws, "real.txt")
	writeFile(t, target, "old\n")
	if err := os.Symlink(target, filepath.Join(ws, "link.txt")); err != nil {
		t.Fatal(err)
	}
	r := call(t, s, contract.ToolWrite, contract.WriteArgs{Path: "link.txt", Content: "new\n"})
	wantStatus(t, r, gotato.ToolResultStatusOK)
	if readFile(t, target) != "new\n" {
		t.Fatal("target not written")
	}
	if info, err := os.Lstat(filepath.Join(ws, "link.txt")); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatal("link replaced")
	}
}
