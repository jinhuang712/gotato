package window

import (
	"maps"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// This file is the lines between the changes of a file: which of them show, and the
// row that stands for the rest.

const (
	// foldLeast is how many lines a fold stands for at least, foldStep how many a press
	// on it shows beside each change, and foldTall its height.
	foldLeast = 4
	foldStep  = 20
	foldTall  = 28
)

// lineRange are lines of a file by their numbers, from one up to before another.
type lineRange struct{ from, to int }

func (r lineRange) holds(no int) bool { return r.from <= no && no < r.to }

// lineAt is the line of a number, and no line for one before the first.
func lineAt(no int) lineRange {
	if no < 1 {
		return lineRange{}
	}
	return lineRange{no, no + 1}
}

// lineFilter reports whether a line between the changes is to show, by its number before and
// after them.
type lineFilter func(before, after int) bool

// unfolded are the rows of the changes with the lines between them that asked wants,
// and a fold for those it does not.
func (t deskText) unfolded(asked lineFilter) []diffRow {
	if len(t.now) == 0 || t.rows[0].kind == diffNote {
		return t.rows
	}
	var out []diffRow
	before, after := 1, 1
	for _, r := range t.rows {
		if r.after > 0 {
			out = t.between(out, before, after, r.after, asked)
			before, after = before+r.after-after, r.after+1
		}
		if r.before > 0 {
			before = r.before + 1
		}
		if r.kind != diffGap {
			out = append(out, r)
		}
	}
	return t.between(out, before, after, len(t.now)+1, asked)
}

// between adds the lines that both sides have from one line after the changes up to
// another: those that asked wants, and a fold for each run of the others that is not short.
func (t deskText) between(rows []diffRow, before, after, end int, asked lineFilter) []diffRow {
	line := func(no int) diffRow {
		of := t.now[no-1]
		return diffRow{kind: diffSame, before: before + no - after, after: no, text: of.text, state: of.state}
	}
	for no := after; no < end; {
		run := no
		for run < end && !asked(before+run-after, run) {
			run++
		}
		if hidden := run - no; hidden >= foldLeast {
			rows = append(rows, diffRow{kind: diffGap, before: before + no - after, after: no, hidden: hidden})
			no = run
		}
		for ; no < min(run+1, end); no++ {
			rows = append(rows, line(no))
		}
	}
	return rows
}

// opened are the lines, by their numbers before the changes, that a press on a fold
// shows: those next to the change over it and to the one under it, or all of a short one.
func (t deskText) opened(fold deskRow) []lineRange {
	all := lineRange{fold.before, fold.before + fold.hidden}
	top, bottom := fold.after == 1, fold.after+fold.hidden > len(t.now)
	switch {
	case fold.hidden <= 2*foldStep:
		return []lineRange{all}
	case top:
		return []lineRange{{all.to - foldStep, all.to}}
	case bottom:
		return []lineRange{{all.from, all.from + foldStep}}
	}
	return []lineRange{{all.from, all.from + foldStep}, {all.to - foldStep, all.to}}
}

// shownLines says which lines between the changes of a file show: those the person
// opened, and those around a comment. A binding that calls it follows both.
func (d *fileDesk) shownLines(path string) lineFilter {
	opened := d.unfolded.Get()[path]
	var noted []lineRange
	for _, n := range d.a.draft.comments() {
		if n.spot.path == path && !n.spot.old && n.spot.no > 0 {
			noted = append(noted, lineRange{n.spot.no - diffContext, n.spot.no + diffContext + 1})
		}
	}
	return func(before, after int) bool {
		return slices.ContainsFunc(opened, func(r lineRange) bool { return r.holds(before) }) ||
			slices.ContainsFunc(noted, func(r lineRange) bool { return r.holds(after) })
	}
}

// unfoldAt shows the lines that a press on a fold asks for.
func (d *fileDesk) unfoldAt(fold deskRow) {
	d.unfold(fold.path, d.texts.Peek()[fold.path].opened(fold)...)
}

// unfold shows more lines of a file, which stay as long as the page is open.
func (d *fileDesk) unfold(path string, lines ...lineRange) {
	next := maps.Clone(d.unfolded.Peek())
	next[path] = slices.Concat(next[path], lines)
	d.unfolded.Set(next)
}

// foldRow builds the row that stands for lines between the changes.
func (l *codeList) foldRow(r deskRow) {
	words := plural(r.hidden, "unchanged line")
	ui.Row().Style(l.notes.over(r)).Children(func() {
		ui.ButtonBase().Key("fold").Label("Show "+words).Style(s.Height(foldTall), s.Grow(1), s.Align(s.Center), s.Justify(s.Start), s.Background(colors.fill), s.TextColor(colors.muted),
			s.Hover(s.Background(colors.fill2), s.TextColor(colors.text2))).
			OnClick(func() { l.unfold(r) }).
			Children(func() {
				ui.Row().Style(s.Width(l.numbersWide()+codeSign), s.NoShrink(true), s.Justify(s.End), s.Padding(0, (codeSign-iconSmall)/2, 0, 0)).Children(func() {
					ui.Icon(iconUnfold).Style(s.Width(iconSmall), s.Height(iconSmall))
				})
				ui.Text(words).Style(s.FontSize(sizeCaption), s.SingleLine(true))
			})
	})
}

// numbersWide is how wide the numbers before the code are, in two columns before that
// of the left one.
func (l *codeList) numbersWide() float32 {
	gutters := l.gutters.Get()
	if l.pairs {
		return gutters.before
	}
	return gutters.before + gutters.after
}
