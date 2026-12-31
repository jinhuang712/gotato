package window

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/ui/syntax"

	"github.com/jinhuang712/gotato/harness/timeline"
)

// This file works out what the page of the files shows of a file: its lines, or
// the lines that changed in one column or in two. What they look like is in
// desk_lines.go.

// deskRowKind is what a row of the page is.
type deskRowKind uint8

const (
	// deskFile names the file that the rows under it are of.
	deskFile deskRowKind = iota
	// deskWords is no line of a file but words about it, and deskGap stands for
	// lines that are left out, of which nothing more is known.
	deskWords
	deskGap
	// deskWait stands for a line of changes that are being worked out.
	deskWait
	// deskFold stands for lines that a press shows.
	deskFold
	// deskLine is a line in one column, and deskPair the lines of both sides
	// beside each other.
	deskLine
	deskPair
	// deskComment holds the comment on the line above it.
	deskComment
)

// lineSpot is a line of a file that a comment can be on: by its number on one of
// the two sides, or, where the number is not known, by its place among the rows of
// the changes. The zero spot is no line.
type lineSpot struct {
	path string
	// old says that the line is of the version before the change.
	old bool
	no  int
	at  int
}

// codeLine is a line as one side has it, with the state in which the coloring of
// its language comes to it. The zero line is a side without one.
type codeLine struct {
	spot  lineSpot
	kind  diffKind
	state uint64
	text  string
	// beside is the line on the other side that this one became or took the place of,
	// or "".
	beside string
	// marked says that the line changed, where the page shows the whole file.
	marked bool
}

// there reports whether the side has a line.
func (l codeLine) there() bool { return l.spot != lineSpot{} }

// deskRow is one row of the page. line is the line of a row in one column, and the
// right one of a pair, whose left one is left. before and after are its numbers on
// the two sides, 0 for one it does not have or that is not known.
type deskRow struct {
	kind          deskRowKind
	path          string
	words         string
	before, after int
	left, line    codeLine
	// hidden is how many lines a fold holds, of which before and after are the first.
	hidden int
	// n tells rows apart that are no line of the file.
	n int
}

// spots are the lines of the row that a comment can be on.
func (r deskRow) spots() []lineSpot {
	var out []lineSpot
	for _, l := range []codeLine{r.left, r.line} {
		if l.there() && !slices.Contains(out, l.spot) {
			out = append(out, l.spot)
		}
	}
	return out
}

// lineOf is the line of the row at a spot.
func (r deskRow) lineOf(spot lineSpot) codeLine {
	if r.left.spot == spot {
		return r.left
	}
	return r.line
}

// deskText is what the page knows of the changes of a file.
type deskText struct {
	rows []diffRow
	// whole says that the rows have the numbers of the lines of the file, and not
	// those of an excerpt.
	whole bool
	// now are the lines of the file after the change, where the rows are of all of it.
	now []sourceLine
}

// sessionText is what a conversation changed in a file whose text is now after.
// Where the text before cannot be worked out with certainty, the rows are the excerpts
// that the calls recorded.
func sessionText(edits []timeline.FileEdit, after string, lang *syntax.Language) deskText {
	if len(edits) > 0 {
		if before, ok := unwound(edits, after); ok {
			return versionDiff(before, after, lang)
		}
	}
	return deskText{rows: sessionDiff(edits)}
}

// versionDiff is what changed between two versions of a whole file, each line colored as
// it is in its own version.
func versionDiff(before, after string, lang *syntax.Language) deskText {
	out := deskText{rows: diffRows(before, after), whole: true, now: linesIn(after, lang)}
	old := linesIn(before, lang)
	for i, r := range out.rows {
		switch {
		case r.after > 0:
			out.rows[i].state = out.now[r.after-1].state
		case r.before > 0:
			out.rows[i].state = old[r.before-1].state
		}
	}
	return out
}

// unwound takes the edits of a conversation back, the last first, from the text
// after them. It reports false where an edit could have been made at more than one
// place, or the text changed since: then nobody can say what stood there.
func unwound(edits []timeline.FileEdit, after string) (before string, ok bool) {
	text := after
	for _, edit := range slices.Backward(edits) {
		if text, ok = takenBack(edit, text); !ok {
			return "", false
		}
	}
	return text, true
}

// takenBack is a text before one edit, given the text after it.
func takenBack(edit timeline.FileEdit, after string) (before string, ok bool) {
	switch edit.Kind {
	case timeline.FileEditCreate:
		return "", after == edit.After
	case timeline.FileEditRewrite:
		return edit.Before, after == edit.After
	case timeline.FileEditAppend:
		return strings.CutSuffix(after, edit.After)
	case timeline.FileEditReplace:
		// [DATA-LOSS] a diff that guesses where an edit was made shows a file that never was.
		if edit.ReplaceAll || !once(after, edit.After) {
			return "", false
		}
		before = strings.Replace(after, edit.After, edit.Before, 1)
		return before, once(before, edit.Before)
	}
	return "", false
}

// once reports whether a text holds the part at one place alone.
func once(text, part string) bool {
	at := strings.Index(text, part)
	return part != "" && at >= 0 && at == strings.LastIndex(text, part)
}

// markedLines are the numbers of the lines that a whole diff added or changed.
func (t deskText) markedLines() map[int]bool {
	if !t.whole {
		return nil
	}
	out := map[int]bool{}
	for _, r := range t.rows {
		if r.kind == diffAdded {
			out[r.after] = true
		}
	}
	return out
}

// sourceRows are the rows of a whole file, with the lines that marked names marked.
func sourceRows(path string, lines []sourceLine, marked map[int]bool) []deskRow {
	out := make([]deskRow, len(lines))
	for i, l := range lines {
		out[i] = deskRow{kind: deskLine, path: path, after: l.no, line: codeLine{spot: lineSpot{path: path, no: l.no}, state: l.state, text: l.text, marked: marked[l.no]}}
	}
	return out
}

// spotAt names the line of row at of a diff.
func spotAt(path string, r diffRow, at int) lineSpot {
	switch {
	case r.kind == diffRemoved && r.before > 0:
		return lineSpot{path: path, old: true, no: r.before}
	case r.after > 0:
		return lineSpot{path: path, no: r.after}
	}
	return lineSpot{path: path, old: r.kind == diffRemoved, at: at + 1}
}

// wordsRow is the row of what is no line of a file, and false for a line.
func wordsRow(path string, r diffRow, at int) (deskRow, bool) {
	switch {
	case r.hidden > 0:
		return deskRow{kind: deskFold, path: path, before: r.before, after: r.after, hidden: r.hidden, n: r.before}, true
	case r.kind == diffGap:
		return deskRow{kind: deskGap, path: path, n: at}, true
	case r.kind == diffNote:
		return deskRow{kind: deskWords, path: path, words: r.text, n: at}, true
	}
	return deskRow{}, false
}

// inlineRows are the rows of a diff in one column.
func inlineRows(path string, rows []diffRow) []deskRow {
	out := make([]deskRow, 0, len(rows))
	beside := partners(rows)
	for at, r := range rows {
		row, words := wordsRow(path, r, at)
		if !words {
			row = deskRow{kind: deskLine, path: path, before: r.before, after: r.after, line: sideOf(path, r, at, beside[at])}
		}
		out = append(out, row)
	}
	return out
}

// pairRows are the rows of a diff in two columns: a line both sides have beside
// itself, and the lines that were removed beside those that took their place.
func pairRows(path string, rows []diffRow) []deskRow {
	var out []deskRow
	for at := 0; at < len(rows); {
		r := rows[at]
		if row, words := wordsRow(path, r, at); words {
			out = append(out, row)
			at++
			continue
		}
		if r.kind == diffSame {
			// A comment on either side of it is on the one line.
			same := sideOf(path, r, at, "")
			out = append(out, deskRow{kind: deskPair, path: path, before: r.before, after: r.after, left: same, line: same})
			at++
			continue
		}
		removed := runOf(rows, at, diffRemoved)
		added := runOf(rows, at+removed, diffAdded)
		out = append(out, replacedRows(path, rows, at, removed, added)...)
		at += removed + added
	}
	return out
}

// replacedRows sets the lines removed from row at on beside those added after them.
func replacedRows(path string, rows []diffRow, at, removed, added int) []deskRow {
	out := make([]deskRow, max(removed, added))
	for i := range out {
		out[i] = deskRow{kind: deskPair, path: path}
	}
	for i := range removed {
		r := rows[at+i]
		out[i].before, out[i].left = r.before, sideOf(path, r, at+i, "")
	}
	for i := range added {
		r := rows[at+removed+i]
		out[i].after, out[i].line = r.after, sideOf(path, r, at+removed+i, "")
	}
	for i := range min(removed, added) {
		out[i].left.beside, out[i].line.beside = out[i].line.text, out[i].left.text
	}
	return out
}

// sideOf is the line that row at of a diff holds, which stands beside another one.
func sideOf(path string, r diffRow, at int, beside string) codeLine {
	return codeLine{spot: spotAt(path, r, at), kind: r.kind, state: r.state, text: cutLine(r.text), beside: cutLine(beside)}
}

// runOf counts the rows of a kind that follow each other from at on.
func runOf(rows []diffRow, at int, kind diffKind) int {
	n := 0
	for at+n < len(rows) && rows[at+n].kind == kind {
		n++
	}
	return n
}

// rowKey names a row among those of the page.
type rowKey struct {
	kind       deskRowKind
	path       string
	left, line lineSpot
	n          int
}

// key names the row. n, the place of the row among those of its file, tells apart
// what is no line.
func (r deskRow) key() rowKey { return rowKey{r.kind, r.path, r.left.spot, r.line.spot, r.n} }
