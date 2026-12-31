package window

import (
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
)

// countedLines are lines with their numbers as words.
func countedLines(count int) string {
	var out strings.Builder
	for i := range count {
		fmt.Fprintf(&out, "line %d\n", i+1)
	}
	return out.String()
}

// drawnRows writes rows: the number after the changes of a line that stayed, a sign for one
// that changed, and the number of lines of a fold in brackets.
func drawnRows(rows []diffRow) string {
	var out []string
	for _, r := range rows {
		switch {
		case r.hidden > 0:
			out = append(out, "["+strconv.Itoa(r.hidden)+"]")
		case r.kind == diffAdded:
			out = append(out, "+")
		case r.kind == diffRemoved:
			out = append(out, "-")
		default:
			out = append(out, strconv.Itoa(r.after))
		}
	}
	return strings.Join(out, " ")
}

// The lines between the changes are a fold, but for those that are asked for, and a fold
// is no shorter than the row that stands for it is worth.
func TestUnfolded(t *testing.T) {
	before := countedLines(40)
	after := strings.Replace(strings.Replace(before, "line 10\n", "line ten\nand more\n", 1), "line 30\n", "", 1)
	text := versionDiff(before, after, nil)
	none := func(int, int) bool { return false }
	if got, want := drawnRows(text.unfolded(none)), "[6] 7 8 9 - + + 12 13 14 [13] 28 29 30 - 31 32 33 [7]"; got != want {
		t.Errorf("the rows are\n%s\nwant\n%s", got, want)
	}
	// Line 20 was the one before the changes, and is 21 after them.
	only := func(before, after int) bool { return before == 20 && after == 21 || after == 38 }
	if got, want := drawnRows(text.unfolded(only)), "[6] 7 8 9 - + + 12 13 14 [6] 21 [6] 28 29 30 - 31 32 33 [4] 38 39 40"; got != want {
		t.Errorf("with two lines asked for the rows are\n%s\nwant\n%s", got, want)
	}
	if got := versionDiff("a\nb\n", "a\nb\n", nil); len(got.unfolded(none)) != 1 {
		t.Errorf("a file with no change has the rows %v", got.unfolded(none))
	}
	if got := drawnRows(versionDiff("a\n", "", nil).unfolded(none)); got != "-" {
		t.Errorf("an emptied file has the rows %s", got)
	}
}

// A press shows the lines next to the changes, and all of a short fold.
func TestOpened(t *testing.T) {
	text := deskText{now: make([]sourceLine, 500)}
	for _, c := range []struct {
		name string
		fold deskRow
		want []lineRange
	}{
		{"a short one", deskRow{before: 100, after: 102, hidden: 2 * foldStep}, []lineRange{{100, 140}}},
		{"the one at the top", deskRow{before: 1, after: 1, hidden: 90}, []lineRange{{71, 91}}},
		{"the one at the end", deskRow{before: 399, after: 401, hidden: 100}, []lineRange{{399, 419}}},
		{"one between two changes", deskRow{before: 100, after: 102, hidden: 90}, []lineRange{{100, 120}, {170, 190}}},
	} {
		if got := text.opened(c.fold); !slices.Equal(got, c.want) {
			t.Errorf("%s opens %v, want %v", c.name, got, c.want)
		}
	}
}

// longFile has the Agent change two lines of a file of 200, and opens it.
func (d *deskRig) longFile() {
	d.t.Helper()
	path := writeVersion(d.t, d.root, "long.txt", strings.Replace(strings.Replace(countedLines(200), "line 60\n", "line sixty\n", 1), "line 150\n", "line 150 and more\n", 1))
	for _, edit := range [][2]string{{"line 60\n", "line sixty\n"}, {"line 150\n", "line 150 and more\n"}} {
		d.k.changeCall(contract.ToolEdit, contract.EditArgs{Path: path, OldText: edit[0], NewText: edit[1]}, map[string]string{contract.MetaPath: path, contract.MetaAdded: "1", contract.MetaRemoved: "1"})
	}
	d.k.rest()
	d.app.viewChange(path)
	d.until("the change", "line sixty")
}

// A press on the lines between the changes shows more of them, in one column and in two,
// and a line with a comment never hides.
func TestAFoldOpens(t *testing.T) {
	d := newDeskRig(t)
	d.tt.Resize(1400, 1400)
	d.longFile()
	d.saysAll("56 unchanged lines", "83 unchanged lines", "47 unchanged lines")
	d.saysNone("line 56")
	d.k.click("Show 56 unchanged lines")
	d.saysAll("line 56", "line 37", "36 unchanged lines")
	d.saysNone("line 36")
	d.k.click("Show 36 unchanged lines")
	d.k.click("Side by side")
	d.saysNone("36 unchanged lines")
	d.k.click("Code")
	d.until("the whole file", "line 1")
	d.app.viewCode(filepath.Join(d.root, "long.txt"), lineAt(100))
	d.until("the line", "line 100")
	d.comments(100, "Say more here.")
	d.k.click("Inline")
	d.until("the change", "line sixty")
	d.saysAll("line 97", "line 100", "Say more here.", "line 103", "33 unchanged lines")
	d.saysNone("line 96", "line 104")
}
