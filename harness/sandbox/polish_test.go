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
	t.Parallel()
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

	// Leading-LF exact match inside CRLF must not double '\r', corrupt deletion, or mix EOLs.
	writeFile(t, path, "x\r\nfoo\r\nz\r\n")
	r = call(t, s, contract.ToolEdit, contract.EditArgs{
		Path:    "win.txt",
		OldText: "\nfoo",
		NewText: "\nbar",
	})
	wantStatus(t, r, models.ToolResultStatusOK)
	if got := readFile(t, path); got != "x\r\nbar\r\nz\r\n" {
		t.Fatalf("leading-LF edit corrupted CRLF: %q", got)
	}

	writeFile(t, path, "x\r\nfoo\r\nz\r\n")
	r = call(t, s, contract.ToolEdit, contract.EditArgs{
		Path:    "win.txt",
		OldText: "\nfoo",
		NewText: "",
	})
	wantStatus(t, r, models.ToolResultStatusOK)
	if got := readFile(t, path); got != "x\r\nz\r\n" {
		t.Fatalf("leading-LF deletion corrupted CRLF: %q", got)
	}

	writeFile(t, path, "x\r\nfoo\r\nz\r\n")
	r = call(t, s, contract.ToolEdit, contract.EditArgs{
		Path:    "win.txt",
		OldText: "\nfoo",
		NewText: "\nbar\nbaz",
	})
	wantStatus(t, r, models.ToolResultStatusOK)
	if got := readFile(t, path); got != "x\r\nbar\r\nbaz\r\nz\r\n" {
		t.Fatalf("leading-LF multiline edit corrupted CRLF: %q", got)
	}

	// Mixed line endings: exact LF match must win over a CRLF block elsewhere in the file.
	writeFile(t, path, "A\nx\ny\nB\r\nx\r\ny\r\n")
	r = call(t, s, contract.ToolEdit, contract.EditArgs{
		Path:    "win.txt",
		OldText: "\nx\ny",
		NewText: "\nX\nY",
	})
	wantStatus(t, r, models.ToolResultStatusOK)
	if got := readFile(t, path); got != "A\nX\nY\nB\r\nx\r\ny\r\n" {
		t.Fatalf("mixed-ending edit replaced wrong block: %q", got)
	}

	// Mixed line endings where exact match follows '\r' must expand only that
	// leading '\r' and edit block 1 rather than jumping to a full-CRLF block 2.
	writeFile(t, path, "A\r\nx\ny\nB\r\nx\r\ny\r\n")
	r = call(t, s, contract.ToolEdit, contract.EditArgs{
		Path:    "win.txt",
		OldText: "\nx\ny",
		NewText: "\nX\nY",
	})
	wantStatus(t, r, models.ToolResultStatusOK)
	if got := readFile(t, path); got != "A\r\nX\nY\nB\r\nx\r\ny\r\n" {
		t.Fatalf("mixed-ending leading-CR edit replaced wrong block: %q", got)
	}

	// Explicit CRLF-to-LF replacement is applied and not silently turned into a no-op.
	writeFile(t, path, "a\r\nb\r\n")
	r = call(t, s, contract.ToolEdit, contract.EditArgs{
		Path:    "win.txt",
		OldText: "a\r\nb",
		NewText: "a\nb",
	})
	wantStatus(t, r, models.ToolResultStatusOK)
	if got := readFile(t, path); got != "a\nb\r\n" {
		t.Fatalf("explicit CRLF->LF edit = %q, want a\\nb\\r\\n", got)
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
	t.Parallel()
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
	t.Parallel()
	o := newOutput(keeper{dir: t.TempDir(), budget: maxKeptBytes}, nil)
	raw := "\x1b[32mgreen\x1b(B\x1b[0m\n\x1b]0;title\x07downloading 10%\rdownloading 50%\rdownloading 100%\r\r\npath1\x00path2\n\x1b]0;unterminated\nkept\n"
	_, _ = o.Write([]byte(raw))
	got := o.settle()
	want := "green\ndownloading 100%\npath1 path2\n0;unterminated\nkept\n"
	if got != want {
		t.Fatalf("cleaned = %q, want %q", got, want)
	}
	if strings.ContainsAny(got, "\x1b\r\x00") {
		t.Fatalf("control bytes remained: %q", got)
	}
}
