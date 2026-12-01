package sandbox

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// Progress never cuts a rune and stops quietly past the runtime's bounds.
func TestOutputProgressBounds(t *testing.T) {
	var pieces []string
	o := newOutput(t.TempDir(), func(text string) { pieces = append(pieces, text) })
	_, _ = o.Write([]byte("x" + strings.Repeat("é", progressPieceBytes)))
	o.flush()
	for _, piece := range pieces {
		if !utf8.ValidString(piece) || len(piece) > progressPieceBytes {
			t.Fatalf("piece of %d bytes, valid %v", len(piece), utf8.ValidString(piece))
		}
	}
	for range 2 * progressMaxPieces {
		_, _ = o.Write([]byte("x\n"))
		o.flush()
	}
	if len(pieces) != progressMaxPieces {
		t.Fatalf("%d pieces, want %d", len(pieces), progressMaxPieces)
	}
	if rest := o.takeRest(); rest != "" {
		t.Fatalf("rest past the bounds = %q", rest)
	}
}

// A short output comes back whole and keeps no file.
func TestOutputShortIsWhole(t *testing.T) {
	o := newOutput(t.TempDir(), nil)
	_, _ = o.Write([]byte("a\nb"))
	if got := o.text(); got != "a\nb" {
		t.Fatalf("text = %q", got)
	}
	if o.file != nil {
		t.Fatal("a short output kept a file")
	}
}

// An output past the memory bound goes to a file that holds all of it.
func TestOutputSpillsToFile(t *testing.T) {
	o := newOutput(t.TempDir(), nil)
	line := []byte(strings.Repeat("z", 1023) + "\n")
	for range 2 * memoryOutputBytes / len(line) {
		_, _ = o.Write(line)
	}
	text := o.text()
	first, _, _ := strings.Cut(text, "\n")
	saved := strings.TrimSuffix(first[strings.Index(first, "/"):], "]")
	if got := len(readFile(t, saved)); got != 2*memoryOutputBytes {
		t.Fatalf("saved %d bytes", got)
	}
}
