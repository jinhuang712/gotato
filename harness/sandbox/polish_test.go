package sandbox

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

func TestEditHandlesCRLFWithoutMixingLineEndings(t *testing.T) {
	s, ws := newTestSandbox(t)
	path := filepath.Join(ws, "win.txt")
	writeFile(t, path, "one\r\ntwo\r\nthree\r\n")

	// Multi-line LF old_text matches CRLF content and preserves CRLF in new_text.
	r := call(t, s, contract.ToolEdit, contract.EditArgs{
		Path:    "win.txt",
		OldText: "one\ntwo",
		NewText: "ONE\nTWO",
	})
	wantStatus(t, r, models.ToolResultStatusOK)
	if got := readFile(t, path); got != "ONE\r\nTWO\r\nthree\r\n" {
		t.Fatalf("after multiline CRLF edit = %q", got)
	}

	// Single-line match inserting multiple lines into a pure-CRLF file preserves CRLF.
	r = call(t, s, contract.ToolEdit, contract.EditArgs{
		Path:    "win.txt",
		OldText: "three",
		NewText: "THREE\nFOUR",
	})
	wantStatus(t, r, models.ToolResultStatusOK)
	if got := readFile(t, path); got != "ONE\r\nTWO\r\nTHREE\r\nFOUR\r\n" {
		t.Fatalf("after single-line expansion = %q", got)
	}

	// Duplicate CRLF match still refuses without replace_all.
	writeFile(t, path, "dup\r\nline\r\ndup\r\nline\r\n")
	r = call(t, s, contract.ToolEdit, contract.EditArgs{
		Path:    "win.txt",
		OldText: "dup\nline",
		NewText: "x\ny",
	})
	wantStatus(t, r, models.ToolResultStatusFailed)
	wantContains(t, r, "found 2 times")
}

func TestReadQuotesUnsafePathsInShellHints(t *testing.T) {
	s, ws := newTestSandbox(t)
	dir := filepath.Join(ws, "dir with spaces & 'quotes'")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	r := call(t, s, contract.ToolRead, contract.ReadArgs{Path: dir})
	wantStatus(t, r, models.ToolResultStatusFailed)
	wantContains(t, r, "ls -la "+shellQuote(dir))

	bin := filepath.Join(ws, "bin file <tag>&1.dat")
	writeFile(t, bin, "abc\x00def")
	r = call(t, s, contract.ToolRead, contract.ReadArgs{Path: bin})
	wantStatus(t, r, models.ToolResultStatusFailed)
	wantContains(t, r, "file "+shellQuote(bin))
}

func TestOutputSanitizesANSIProgressAndNUL(t *testing.T) {
	o := newOutput(keeper{dir: t.TempDir(), budget: maxKeptBytes}, nil)
	raw := "\x1b[32mgreen\x1b[0m\x00\n\x1b]0;title\x07downloading 10%\rdownloading 50%\rdownloading 100%\r\ndone\n"
	_, _ = o.Write([]byte(raw))
	got := o.settle()
	want := "green\ndownloading 100%\ndone\n"
	if got != want {
		t.Fatalf("cleaned = %q, want %q", got, want)
	}
	if strings.ContainsAny(got, "\x1b\r\x00") {
		t.Fatalf("control bytes remained: %q", got)
	}
}
