package window

import (
	"reflect"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui/syntax"

	"github.com/jinhuang712/gotato/harness/timeline"
)

// A file is shown as it was before the conversation only where every edit can be
// taken back with certainty.
func TestUnwound(t *testing.T) {
	replace := func(before, after string) timeline.FileEdit {
		return timeline.FileEdit{Kind: timeline.FileEditReplace, Before: before, After: after}
	}
	for _, c := range []struct {
		name, after string
		edits       []timeline.FileEdit
		want        string
		ok          bool
	}{
		{"one edit", "a\nB\nc\n", []timeline.FileEdit{replace("b", "B")}, "a\nb\nc\n", true},
		{"edits that build on each other", "a\nB2\nc\n", []timeline.FileEdit{replace("b", "B"), replace("B\nc", "B2\nc")}, "a\nb\nc\n", true},
		{"a new file that was edited", "x\ny\n", []timeline.FileEdit{{Kind: timeline.FileEditCreate, After: "x\nz\n"}, replace("z", "y")}, "", true},
		{"a write over a write", "two\n", []timeline.FileEdit{{Kind: timeline.FileEditRewrite, Before: "one\n", After: "two\n"}}, "one\n", true},
		{"text at the end", "a\nb\n", []timeline.FileEdit{{Kind: timeline.FileEditAppend, After: "b\n"}}, "a\n", true},
		{"the new text stands twice", "B\nB\n", []timeline.FileEdit{replace("b", "B")}, "", false},
		{"the new text overlaps itself", "aaa", []timeline.FileEdit{replace("b", "aa")}, "", false},
		{"the old text stands beside it", "b\nB\n", []timeline.FileEdit{replace("b", "B")}, "", false},
		{"text was taken out", "a\nc\n", []timeline.FileEdit{replace("b\n", "")}, "", false},
		{"every place was changed", "B\n", []timeline.FileEdit{{Kind: timeline.FileEditReplace, Before: "b", After: "B", ReplaceAll: true}}, "", false},
		{"the file changed since", "a\nq\nc\n", []timeline.FileEdit{replace("b", "B")}, "", false},
		{"a new file changed since", "y", []timeline.FileEdit{{Kind: timeline.FileEditCreate, After: "x"}}, "", false},
		{"a change with no text", "a", []timeline.FileEdit{{Kind: timeline.FileEditUnknown}}, "", false},
	} {
		if got, ok := unwound(c.edits, c.after); got != c.want || ok != c.ok {
			t.Errorf("%s: %q, %v, want %q, %v", c.name, got, ok, c.want, c.ok)
		}
	}
}

// The changes of a conversation carry the numbers of the file where they are known,
// and are the recorded excerpts where not.
func TestSessionText(t *testing.T) {
	edits := []timeline.FileEdit{{Kind: timeline.FileEditReplace, Before: "b", After: "B"}}
	whole := sessionText(edits, "a\nB\nc\n", nil)
	if want := map[int]bool{2: true}; !whole.whole || !reflect.DeepEqual(whole.markedLines(), want) {
		t.Errorf("a file that can be worked out marks %v of %v", whole.markedLines(), whole.rows)
	}
	for name, got := range map[string]deskText{
		"emptied": sessionText(edits, "", nil),
		"changed": sessionText(edits, "a\nq\n", nil),
	} {
		if got.whole || got.markedLines() != nil || got.rows[0].text != "Edit · excerpt" {
			t.Errorf("%s: %+v", name, got)
		}
	}
	if got := sessionText(nil, "a", nil); got.whole || got.rows[0].text != noRecordedText {
		t.Errorf("no recorded edit: %+v", got)
	}
}

// Each line of a diff is colored as it is in its whole file.
func TestRowsAreColoredInTheirFile(t *testing.T) {
	lang := syntax.LanguageFor("a.go")
	before := "package a\n\n/* one\ntwo\n*/\nvar x = 1\n"
	after := strings.Replace(before, "two", "three", 1)
	states := map[string]uint64{}
	for _, r := range coloredRows(before, after, lang) {
		states[r.text] = r.state
	}
	if states["two"] == 0 || states["two"] != states["three"] || states["var x = 1"] != states["package a"] {
		t.Errorf("the states are %v", states)
	}
}

// Side by side, a line that took the place of another stands beside it, and one
// that did not has nothing beside it.
func TestPairRows(t *testing.T) {
	rows := pairRows("a.go", diffRows("a\nb\nc\nd\n", "a\nB\nC\nX\nd\n"))
	type side struct {
		before, after int
		left, right   string
	}
	var got []side
	for _, r := range rows {
		got = append(got, side{r.before, r.after, r.left.text, r.line.text})
	}
	want := []side{{1, 1, "a", "a"}, {2, 2, "b", "B"}, {3, 3, "c", "C"}, {0, 4, "", "X"}, {4, 5, "d", "d"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("the pairs are %+v, want %+v", got, want)
	}
	if rows[3].left.there() || !rows[3].line.there() {
		t.Error("a new line has one on the other side")
	}
}

// A comment is on the same line in one column as in two, and in the whole file.
func TestSpotsAreTheSameInEveryView(t *testing.T) {
	const before, after = "a\nb\nc\n", "a\nB\nc\nd\n"
	spots := func(rows []deskRow) map[lineSpot]bool {
		out := map[lineSpot]bool{}
		for _, r := range rows {
			for _, spot := range r.spots() {
				out[spot] = true
			}
		}
		return out
	}
	diff := diffRows(before, after)
	inline, pairs := spots(inlineRows("a.go", diff)), spots(pairRows("a.go", diff))
	if !reflect.DeepEqual(inline, pairs) {
		t.Errorf("in one column the lines are %v, in two %v", inline, pairs)
	}
	var file fileContent
	file.text = after
	file.readLines(nil)
	for spot := range spots(sourceRows("a.go", file.lines, nil)) {
		if !inline[spot] {
			t.Errorf("%v of the file is no line of its changes", spot)
		}
	}
	excerpt := inlineRows("a.go", sessionDiff([]timeline.FileEdit{{Kind: timeline.FileEditReplace, Before: "b", After: "b\nb"}}))
	if n := len(spots(excerpt)); n != 2 {
		t.Errorf("two alike lines of an excerpt are %d", n)
	}
}
