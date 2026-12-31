package window

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// finds opens the find field of what shows, and types a text in it.
func (d *deskRig) finds(text string) {
	d.t.Helper()
	find := d.app.prefs.keys[shortcutFind]
	d.tt.Key(find.Mods, find.Key)
	d.k.rest()
	d.tt.Type(text)
	d.k.rest()
}

// inFile reports whether the find field of the page is open.
func (d *deskRig) inFile() bool {
	f := d.app.files.find.Peek()
	return f != nil && f.open.Peek()
}

// The find field looks in the open file, from where it is scrolled. A match that only a
// fold holds opens it, and Escape closes the field before the page.
func TestFindInAFile(t *testing.T) {
	d := newDeskRig(t)
	d.longFile()
	d.finds("LINE 1")
	// The first 58 are in folds, and line 150 stands on both sides.
	d.saysAll("59 of 112", "56 unchanged lines", "83 unchanged lines")
	if !d.inFile() || d.app.find.open.Peek() {
		t.Error("find did not open in the file alone")
	}
	d.tt.Key(ui.Cmd, ui.KeyA)
	d.tt.Type("line 110")
	d.k.rest()
	d.saysAll("1 of 1")
	d.k.until("the line in the fold", func() bool { return d.shows("line 110") && d.shows("line 107") && d.shows("line 113") })
	d.saysNone("line 106", "line 114")
	d.tt.Key(ui.Cmd, ui.KeyA)
	d.tt.Type("and more")
	d.k.rest()
	d.saysAll("1 of 1", "line 150 and more")
	d.tt.Key(ui.Cmd, ui.KeyA)
	d.tt.Type("nowhere")
	d.k.rest()
	d.saysAll("No matches")
	d.tt.Key(0, ui.KeyEscape)
	d.k.rest()
	if d.inFile() {
		t.Error("Escape left the find field open")
	}
	d.saysAll("Collapse to card")
	d.tt.Key(0, ui.KeyEscape)
	d.k.rest()
	d.saysNone("Collapse to card")
}

// Enter goes on from match to match and round the end, in the whole code as in the
// changes, and a line that both columns show counts once.
func TestFindGoesOn(t *testing.T) {
	d := newDeskRig(t)
	d.finds("writeheader")
	d.saysAll("1 of 3")
	for _, want := range []string{"2 of 3", "3 of 3", "1 of 3"} {
		d.tt.Key(0, ui.KeyEnter)
		d.k.rest()
		d.saysAll(want)
	}
	d.tt.Key(ui.Shift, ui.KeyEnter)
	d.k.rest()
	d.saysAll("3 of 3")
	d.k.click("Side by side")
	d.saysAll("3 of 3")
	d.k.click("Code")
	d.until("the whole file", "package server")
	d.saysAll("1 of 2")
}

// A page of Markdown is searched as it reads, and a file outside the folder as any other.
func TestFindInOtherPages(t *testing.T) {
	d := newDeskRig(t)
	d.shown("GUIDE.md", deskGuide)
	d.until("the page laid out", "How an order travels")
	d.finds("order")
	d.until("the count", "1 of 5")
	d.tt.Key(0, ui.KeyEnter)
	d.until("the next match", "2 of 5")
	d.shown("web/chart.png", chartOf(t))
	d.until("the picture", "1,200 × 640")
	d.saysNone("2 of 5", "No matches")
	d.app.panes.close()
	d.k.rest()
	d.app.previewFile(fileAt(writeVersion(t, t.TempDir(), "other.go", "package other\n")), lineRange{})
	d.until("the file", "package other")
	d.finds("other")
	d.saysAll("1 of 1")
	d.tt.Key(0, ui.KeyEscape)
	d.k.rest()
	d.saysNone("1 of 1")
	d.saysAll("package other")
}

// Beside the conversation the shortcut looks where the pointer is.
func TestFindFollowsThePointer(t *testing.T) {
	d := newDeskRig(t)
	d.tt.Resize(1400, 860)
	d.app.edge.rest(edgeUsual)
	d.k.rest()
	d.tt.MoveTo(d.mustFind("save(order)").Center())
	d.finds("order")
	if !d.inFile() || d.app.find.open.Peek() {
		t.Error("over the page find did not open in the file alone")
	}
	d.tt.Key(0, ui.KeyEscape)
	d.k.rest()
	d.tt.MoveTo(d.mustFind("Sort the invoices").Center())
	d.finds("invoices")
	if d.inFile() || !d.app.find.open.Peek() {
		t.Error("over the conversation find did not open there alone")
	}
	d.saysAll("1 of 1")
}

// What is copied is the code as it is in the file: with the indent of a line that wraps,
// of two columns the one the selection starts in, and all of a file that is longer than
// the page.
func TestCodeIsCopiedAsWritten(t *testing.T) {
	d := newDeskRig(t)
	drag := func(from, to string) string {
		d.t.Helper()
		start, end := d.mustFind(from), d.mustFind(to)
		d.tt.Press(ui.Point{X: start.X + 1, Y: start.Y + 5}, 0)
		d.tt.MoveTo(ui.Point{X: end.X + end.W - 1, Y: end.Y + end.H - 5})
		d.tt.Release(ui.Point{X: end.X + end.W - 1, Y: end.Y + end.H - 5})
		d.tt.Key(ui.Cmd, ui.KeyC)
		d.k.rest()
		return d.tt.Clipboard()
	}
	if got, want := drag("return", "save(order)"), "return\n\t}\n\tsave(order)"; got != want {
		t.Errorf("copied %q, want %q", got, want)
	}
	d.k.click("Side by side")
	if got, want := drag("return", "w.WriteHeader(http.StatusCreated)"), "return\n\t}\n\tsave(order)\n\tw.WriteHeader(http.StatusCreated)"; got != want {
		t.Errorf("of two columns copied %q, want %q", got, want)
	}
	path := writeVersion(t, d.root, "long.txt", countedLines(3000))
	d.app.viewCode(path, lineRange{})
	d.until("the file", "line 9")
	drag("line 2", "line 3")
	d.tt.Key(ui.Cmd, ui.KeyA)
	d.tt.Key(ui.Cmd, ui.KeyC)
	if got, want := d.tt.Clipboard(), strings.TrimSuffix(countedLines(3000), "\n"); got != want {
		t.Errorf("of %s with %d lines copied %d", filepath.Base(path), 3000, strings.Count(got, "\n")+1)
	}
}
