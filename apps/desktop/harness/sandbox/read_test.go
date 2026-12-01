package sandbox

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/apps/desktop/contract"
	"github.com/jinhuang712/gotato/models"
)

// numbered returns n lines "line 1\n" to "line n\n".
func numbered(n int) string {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&b, "line %d\n", i)
	}
	return b.String()
}

// A read returns the window it was asked for, raw, and a continuation line
// when lines remain.
func TestReadWindowsAndContinues(t *testing.T) {
	s, ws := newTestSandbox(t)
	writeFile(t, filepath.Join(ws, "a.txt"), numbered(10))

	r := call(t, s, contract.ToolRead, contract.ReadArgs{Path: "a.txt", Offset: 3, Limit: 2})
	wantStatus(t, r, models.ToolResultStatusOK)
	want := "line 3\nline 4\n[Lines 3-4 of 10. Read on with offset=5.]"
	if got := textOf(r); got != want {
		t.Fatalf("text = %q, want %q", got, want)
	}
	if r.Metadata[contract.MetaLines] != "3-4" || r.Metadata[contract.MetaPath] != filepath.Join(ws, "a.txt") {
		t.Fatalf("metadata = %v", r.Metadata)
	}

	r = call(t, s, contract.ToolRead, contract.ReadArgs{Path: "a.txt", Offset: 9})
	if got := textOf(r); got != "line 9\nline 10\n" {
		t.Fatalf("tail text = %q", got)
	}
}

// A read past 2,000 lines stops at the default limit.
func TestReadDefaultLimit(t *testing.T) {
	s, ws := newTestSandbox(t)
	writeFile(t, filepath.Join(ws, "big.txt"), numbered(2500))
	r := call(t, s, contract.ToolRead, contract.ReadArgs{Path: filepath.Join(ws, "big.txt")})
	wantContains(t, r, "line 2000\n[Lines 1-2000 of 2500. Read on with offset=2001.]")
	if strings.Contains(textOf(r), "line 2001\n") {
		t.Fatal("read past the default limit")
	}
}

// A read stops at 50 KiB on a line end, and cuts a single long line with a note.
func TestReadByteCap(t *testing.T) {
	s, ws := newTestSandbox(t)
	line := strings.Repeat("x", 99) + "\n"
	writeFile(t, filepath.Join(ws, "wide.txt"), strings.Repeat(line, 1000))
	r := call(t, s, contract.ToolRead, contract.ReadArgs{Path: "wide.txt"})
	text := textOf(r)
	body, note, _ := strings.Cut(text, "[Lines 1-512 of 1000.")
	if note == "" || len(body) > maxResultBytes || !strings.HasSuffix(body, "\n") {
		t.Fatalf("cut wrong: %d bytes, tail %q", len(body), text[len(text)-80:])
	}

	writeFile(t, filepath.Join(ws, "long.txt"), strings.Repeat("y", 2*maxResultBytes)+"\nend\n")
	r = call(t, s, contract.ToolRead, contract.ReadArgs{Path: "long.txt"})
	wantContains(t, r, "[Line 1 was cut at 51200 of 102400 bytes.", "Read on with offset=2.]")
}

// Binary files, images, directories and missing files are failed results
// that say what to do instead.
func TestReadRefusals(t *testing.T) {
	s, ws := newTestSandbox(t)
	writeFile(t, filepath.Join(ws, "bin.dat"), "abc\x00def")
	writeFile(t, filepath.Join(ws, "pic.png"), "not really")
	if err := os.Mkdir(filepath.Join(ws, "dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		"bin.dat": "binary",
		"pic.png": "image",
		"dir":     "bash",
		"missing": "not found",
	}
	for path, want := range cases {
		r := call(t, s, contract.ToolRead, contract.ReadArgs{Path: path})
		wantStatus(t, r, models.ToolResultStatusFailed)
		wantContains(t, r, want)
	}
}

// A read outside the workspace is allowed.
func TestReadOutsideWorkspace(t *testing.T) {
	s, _ := newTestSandbox(t)
	other := filepath.Join(t.TempDir(), "o.txt")
	writeFile(t, other, "hi\n")
	r := call(t, s, contract.ToolRead, contract.ReadArgs{Path: other})
	wantStatus(t, r, models.ToolResultStatusOK)
	if textOf(r) != "hi\n" {
		t.Fatalf("text = %q", textOf(r))
	}
}
