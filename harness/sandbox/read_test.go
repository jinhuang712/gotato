package sandbox

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/internal/picture/picturetest"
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
	t.Parallel()
	s, ws := newTestSandbox(t)
	writeFile(t, filepath.Join(ws, "a.txt"), numbered(10))

	r := call(t, s, contract.ToolRead, contract.ReadArgs{Path: "a.txt", Offset: 3, Limit: 2})
	wantStatus(t, r, models.ToolResultStatusOK)
	want := "line 3\nline 4\n[Lines 3-4 of 10.]"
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
	t.Parallel()
	s, ws := newTestSandbox(t)
	writeFile(t, filepath.Join(ws, "big.txt"), numbered(2500))
	r := call(t, s, contract.ToolRead, contract.ReadArgs{Path: filepath.Join(ws, "big.txt")})
	wantContains(t, r, "line 2000\n[Lines 1-2000 of 2500. Read on with offset=2001.]")
	if strings.Contains(textOf(r), "line 2001\n") {
		t.Fatal("read past the default limit")
	}
}

// pageBytes is the default page of a ReadBack, the most a result may hold for
// the runtime to leave it whole in the Context.
const pageBytes = 32 * 1024

// A read stops at 30 KiB on a line end, and cuts a single long line with a note.
func TestReadByteCap(t *testing.T) {
	t.Parallel()
	s, ws := newTestSandbox(t)
	line := strings.Repeat("x", 99) + "\n"
	writeFile(t, filepath.Join(ws, "wide.txt"), strings.Repeat(line, 1000))
	r := call(t, s, contract.ToolRead, contract.ReadArgs{Path: "wide.txt"})
	text := textOf(r)
	body, note, _ := strings.Cut(text, "[Lines 1-307 of 1000.")
	if note == "" || len(body) > maxReadBytes || !strings.HasSuffix(body, "\n") {
		t.Fatalf("cut wrong: %d bytes, tail %q", len(body), text[len(text)-80:])
	}

	writeFile(t, filepath.Join(ws, "long.txt"), strings.Repeat("y", 2*maxReadBytes)+"\nend\n")
	r = call(t, s, contract.ToolRead, contract.ReadArgs{Path: "long.txt"})
	wantContains(t, r, "[Line 1 was cut at 30720 of 61440 bytes.", "Read on with offset=2.]")
}

// A read result, closing note included, stays within one page for a file of
// many lines and for a file whose first line is longer than the bound.
func TestReadResultStaysWithinOnePage(t *testing.T) {
	t.Parallel()
	s, ws := newTestSandbox(t)
	writeFile(t, filepath.Join(ws, "many.txt"), strings.Repeat(strings.Repeat("x", 99)+"\n", 3000))
	writeFile(t, filepath.Join(ws, "long.txt"), strings.Repeat("y", 1<<20)+"\nend\n")
	for _, name := range []string{"many.txt", "long.txt"} {
		r := call(t, s, contract.ToolRead, contract.ReadArgs{Path: name})
		wantStatus(t, r, models.ToolResultStatusOK)
		got := len(textOf(r))
		t.Logf("%s: %d bytes", name, got)
		if got > pageBytes {
			t.Errorf("%s: the result holds %d bytes, want at most %d", name, got, pageBytes)
		}
	}
}

// Binary files, images, directories and missing files are failed results
// that say what to do instead.
func TestReadRefusals(t *testing.T) {
	t.Parallel()
	s, ws := newTestSandbox(t)
	writeFile(t, filepath.Join(ws, "bin.dat"), "abc\x00def")
	writeImage(t, ws, "pic.png", picturetest.PNG(t, picturetest.Gradient(2, 2)))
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
	t.Parallel()
	s, _ := newTestSandbox(t)
	other := filepath.Join(t.TempDir(), "o.txt")
	writeFile(t, other, "hi\n")
	r := call(t, s, contract.ToolRead, contract.ReadArgs{Path: other})
	wantStatus(t, r, models.ToolResultStatusOK)
	if textOf(r) != "hi\n" {
		t.Fatalf("text = %q", textOf(r))
	}
}

// A read of the missing middle of a log stops at the last requested line,
// even when it takes more than one page to get there.
func TestReadKeepsTheRangeAcrossPages(t *testing.T) {
	t.Parallel()
	s, ws := newTestSandbox(t)
	line := strings.Repeat("x", 99) + "\n"
	writeFile(t, filepath.Join(ws, "log"), strings.Repeat(line, 400))
	r := call(t, s, contract.ToolRead, contract.ReadArgs{Path: "log", Offset: 10, Limit: 310})
	wantContains(t, r, "[Lines 10-316 of 400. Read on with offset=317 and limit=3.]")
	r = call(t, s, contract.ToolRead, contract.ReadArgs{Path: "log", Offset: 317, Limit: 3})
	if got := textOf(r); got != strings.Repeat(line, 3)+"[Lines 317-319 of 400.]" {
		t.Errorf("end of range: %q", got)
	}
	writeFile(t, filepath.Join(ws, "short"), numbered(2200))
	r = call(t, s, contract.ToolRead, contract.ReadArgs{Path: "short", Offset: 5, Limit: 2100})
	wantContains(t, r, "[Lines 5-2004 of 2200. Read on with offset=2005 and limit=100.]")
}

func TestReadAtByteBoundaryAndUnalignedText(t *testing.T) {
	t.Parallel()
	s, ws := newTestSandbox(t)
	read := func(line string) string {
		writeFile(t, filepath.Join(ws, "input.txt"), line+"\nend\n")
		return textOf(call(t, s, contract.ToolRead, contract.ReadArgs{Path: "input.txt"}))
	}
	atLimit := strings.Repeat("x", maxReadBytes)
	if got := read(atLimit); !strings.HasPrefix(got, atLimit+"\n[Lines 1-1 of 2.") {
		t.Errorf("a full line was reported as cut: %q", got[max(0, len(got)-130):])
	}
	prefix := strings.Repeat("é", maxReadBytes/2)
	if got := read(prefix + "tail"); !strings.Contains(got, "cut -b 30721-") {
		t.Error("continuation must use a byte offset")
	}
	if got := read(atLimit + "\x80"); !strings.HasPrefix(got, atLimit) {
		t.Error("an invalid continuation byte removed adjacent ASCII")
	}
}
