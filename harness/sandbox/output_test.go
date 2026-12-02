package sandbox

import (
	"fmt"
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
	_, saved := cutNote(t, o.text())
	if got := len(readFile(t, saved)); got != 2*memoryOutputBytes {
		t.Fatalf("saved %d bytes", got)
	}
}

// One line longer than the caps is cut inside the line, at whole runes, and
// the note gives the bytes it left out and no read, which goes by lines.
func TestOutputCutsInsideOneLongLine(t *testing.T) {
	o := newOutput(t.TempDir(), nil)
	_, _ = o.Write([]byte("x" + strings.Repeat("é", maxOutputBytes) + "\n"))
	text := o.text()
	note, saved := cutNote(t, text)
	first, last, _ := strings.Cut(text, "\n"+note+"\n")
	if !utf8.ValidString(first) || !utf8.ValidString(last) {
		t.Fatalf("a rune was cut: start valid %v, end valid %v", utf8.ValidString(first), utf8.ValidString(last))
	}
	if !strings.HasPrefix(first, "xé") || !strings.HasSuffix(last, "é\n") || len(first) > outputPartBytes || len(last) > outputPartBytes {
		t.Fatalf("the cut keeps %d and %d bytes", len(first), len(last))
	}
	total := 2*maxOutputBytes + 2
	if want := fmt.Sprintf("[Output cut here: lines 1 to 1 of 1, %d of %d bytes. All of it: ", total-len(first)-len(last), total); !strings.HasPrefix(note, want) {
		t.Fatalf("note = %q, want it to start with %q", note, want)
	}
	if got := len(readFile(t, saved)); got != total {
		t.Fatalf("saved %d bytes, want %d", got, total)
	}
}

// An output at the caps comes back whole.
func TestOutputAtTheCapsIsWhole(t *testing.T) {
	for name, whole := range map[string]string{
		"bytes": strings.Repeat("y", maxOutputBytes),
		"lines": strings.Repeat("\n", maxResultLines),
	} {
		o := newOutput(t.TempDir(), nil)
		_, _ = o.Write([]byte(whole))
		if got := o.text(); got != whole {
			t.Fatalf("%s: an output at the cap was cut to %d bytes", name, len(got))
		}
	}
}
