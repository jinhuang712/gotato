package sandbox

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// Progress never cuts a rune and stops quietly past the runtime's bounds.
func TestOutputProgressBounds(t *testing.T) {
	t.Parallel()
	var pieces []string
	o := newOutput(keeper{dir: t.TempDir(), budget: maxKeptBytes}, func(text string) { pieces = append(pieces, text) })
	_, _ = o.Write([]byte("x" + strings.Repeat("é", progressPieceBytes)))
	o.progress.flush()
	for _, piece := range pieces {
		if !utf8.ValidString(piece) || len(piece) > progressPieceBytes {
			t.Fatalf("piece of %d bytes, valid %v", len(piece), utf8.ValidString(piece))
		}
	}
	for range 2 * progressMaxPieces {
		_, _ = o.Write([]byte("x\n"))
		o.progress.flush()
	}
	if len(pieces) != progressMaxPieces {
		t.Fatalf("%d pieces, want %d", len(pieces), progressMaxPieces)
	}
	if rest := o.progress.takeRest(); rest != "" {
		t.Fatalf("rest past the bounds = %q", rest)
	}
}

// A short output comes back whole and keeps no file.
func TestOutputShortIsWhole(t *testing.T) {
	t.Parallel()
	o := newOutput(keeper{dir: t.TempDir(), budget: maxKeptBytes}, nil)
	_, _ = o.Write([]byte("a\nb"))
	if got := o.settle(); got != "a\nb" {
		t.Fatalf("text = %q", got)
	}
	if o.file != nil {
		t.Fatal("a short output kept a file")
	}
}

// An output past the memory bound goes to a file that holds all of it.
func TestOutputSpillsToFile(t *testing.T) {
	t.Parallel()
	o := newOutput(keeper{dir: t.TempDir(), budget: maxKeptBytes}, nil)
	line := []byte(strings.Repeat("z", 1023) + "\n")
	for range 2 * memoryOutputBytes / len(line) {
		_, _ = o.Write(line)
	}
	_, saved := cutNote(t, o.settle())
	if got := len(readFile(t, saved)); got != 2*memoryOutputBytes {
		t.Fatalf("saved %d bytes", got)
	}
}

// One line longer than the caps is cut inside the line, at whole runes, and
// the note gives the bytes it left out and no read, which goes by lines.
func TestOutputCutsInsideOneLongLine(t *testing.T) {
	t.Parallel()
	o := newOutput(keeper{dir: t.TempDir(), budget: maxKeptBytes}, nil)
	_, _ = o.Write([]byte("x" + strings.Repeat("é", maxOutputBytes) + "\n"))
	text := o.settle()
	note, saved := cutNote(t, text)
	first, last, _ := strings.Cut(text, "\n"+note+"\n")
	if !utf8.ValidString(first) || !utf8.ValidString(last) {
		t.Fatalf("a rune was cut: start valid %v, end valid %v", utf8.ValidString(first), utf8.ValidString(last))
	}
	if !strings.HasPrefix(first, "xé") || !strings.HasSuffix(last, "é\n") || len(first) > savedPreviewBytes || len(last) > savedPreviewBytes {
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
	t.Parallel()
	for name, whole := range map[string]string{
		"bytes": strings.Repeat("y", maxOutputBytes),
		"lines": strings.Repeat("\n", maxResultLines),
	} {
		o := newOutput(keeper{dir: t.TempDir(), budget: maxKeptBytes}, nil)
		_, _ = o.Write([]byte(whole))
		if got := o.settle(); got != whole {
			t.Fatalf("%s: an output at the cap was cut to %d bytes", name, len(got))
		}
	}
}

// Identical cut outputs reuse one saved file instead of storing a second copy.
func TestOutputDeduplicatesIdenticalSavedOutputs(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	small := strings.Repeat("line of output\n", maxResultLines+50)
	o1 := newOutput(keeper{dir: dir, budget: maxKeptBytes}, nil)
	_, _ = o1.Write([]byte(small))
	_, first := cutNote(t, o1.settle())

	o2 := newOutput(keeper{dir: dir, budget: maxKeptBytes}, nil)
	_, _ = o2.Write([]byte(small))
	_, second := cutNote(t, o2.settle())
	if first != second {
		t.Fatalf("identical outputs wrote two files: %q and %q", first, second)
	}

	// Also verify deduplication for outputs spilled to a temporary file (> memoryOutputBytes).
	chunk := []byte(strings.Repeat("b", 1023) + "\n")
	writeBig := func() string {
		o := newOutput(keeper{dir: dir, budget: maxKeptBytes}, nil)
		defer o.discard()
		for range (memoryOutputBytes / len(chunk)) + 10 {
			_, _ = o.Write(chunk)
		}
		_, path := cutNote(t, o.settle())
		return path
	}
	big1, big2 := writeBig(), writeBig()
	if big1 != big2 {
		t.Fatalf("identical spilled outputs wrote two files: %q and %q", big1, big2)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("dir holds %d files, want 2 deduplicated outputs", len(entries))
	}
}

// A single output past maxSaved caps the file on disk while keeping the tail
// and true totals in the cut note.
func TestOutputCapsSingleSavedFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	o := newOutput(keeper{dir: dir, budget: maxKeptBytes}, nil)
	defer o.discard()
	o.maxSaved = maxOutputBytes + 4096
	body := strings.Repeat("0123456789abcdef\n", 4000) // 68,000 bytes > maxSaved
	_, _ = o.Write([]byte(body))
	text := o.settle()

	var note string
	for line := range strings.SplitSeq(text, "\n") {
		if strings.HasPrefix(line, "[Output cut here: ") {
			note = line
			break
		}
	}
	wantPrefix := fmt.Sprintf("First %d bytes: ", o.maxSaved)
	_, saved, ok := strings.Cut(strings.TrimSuffix(note, "]"), wantPrefix)
	if !ok {
		t.Fatalf("cut note = %q, want %q", note, wantPrefix)
	}
	if got := len(readFile(t, saved)); got != o.maxSaved {
		t.Fatalf("saved %d bytes, want %d", got, o.maxSaved)
	}
	if !strings.Contains(note, fmt.Sprintf("of %d bytes.", len(body))) {
		t.Errorf("cut note = %q, want true total %d bytes", note, len(body))
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || filepath.Join(dir, entries[0].Name()) != saved {
		t.Errorf("unexpected leftover files: %v", entries)
	}
}

// Saving outputs past maxDir evicts oldest saved outputs while keeping the
// newest output and leaving agent-owned files untouched.
func TestOutputPrunesOldestSavedFilesPastSessionBudget(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	keepUser := filepath.Join(dir, "draft.txt")
	writeFile(t, keepUser, "keep me")
	keepTask := filepath.Join(dir, "task-12345678.log")
	writeFile(t, keepTask, "task log")

	saveOne := func(ch string, budget int, at time.Time) string {
		o := newOutput(keeper{dir: dir, budget: maxKeptBytes}, nil)
		o.files.budget = int64(budget)
		_, _ = o.Write([]byte(strings.Repeat(ch, maxOutputBytes+1024)))
		_, path := cutNote(t, o.settle())
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
		return path
	}
	base := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	size := maxOutputBytes + 1024
	budget := 2*size + 100
	first := saveOne("a", budget, base)
	second := saveOne("b", budget, base.Add(time.Minute))
	third := saveOne("c", budget, base.Add(2*time.Minute))

	if _, err := os.Stat(first); !os.IsNotExist(err) {
		t.Errorf("oldest saved output %s was not evicted: %v", first, err)
	}
	for _, kept := range []string{second, third, keepUser, keepTask} {
		if _, err := os.Stat(kept); err != nil {
			t.Errorf("expected %s to remain: %v", kept, err)
		}
	}
}

// A partial or failed save must not send the model to a missing middle.
func TestOutputWithNoCompleteFileKeepsTheLongerPreview(t *testing.T) {
	t.Parallel()
	for _, capped := range []bool{false, true} {
		dir := t.TempDir()
		o := newOutput(keeper{dir: dir, budget: maxKeptBytes}, nil)
		if capped {
			o.maxSaved = maxOutputBytes + 1
		} else {
			o.files.dir = filepath.Join(dir, "file")
			writeFile(t, o.files.dir, "not a directory")
		}
		line := strings.Repeat("x", 99) + "\n"
		_, _ = o.Write([]byte(strings.Repeat(line, 1000)))
		text := o.settle()
		if strings.Contains(text, "Read them with read") || !strings.HasSuffix(text, strings.Repeat(line, 81)) {
			t.Errorf("capped=%t: expected the full tail without an unusable read hint", capped)
		}
	}
}

func TestOutputCutWithInvalidUTF8Tail(t *testing.T) {
	t.Parallel()
	o := newOutput(keeper{dir: t.TempDir(), budget: maxKeptBytes}, nil)
	line := strings.Repeat("x", maxOutputBytes) + strings.Repeat("\x80", outputPartBytes)
	_, _ = o.Write([]byte(line))
	text := o.settle()
	if !strings.Contains(text, "lines 1 to 1 of 1") || !strings.HasSuffix(text, strings.Repeat("\x80", savedPreviewBytes)) {
		t.Errorf("lost invalid tail or counted another line, result has %d bytes", len(text))
	}
}
