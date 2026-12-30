package window

import (
	"math"
	"slices"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/syntax"
)

// The sizes of a line of code, in points.
const (
	// codePitch is its height, codeSign the width of the column of its sign and
	// codeEnd the room after it.
	codePitch = 22
	codeSign  = 22
	codeEnd   = 12
	// codeHead is the room over the first line, and codeFoot that under the last one,
	// where the button to the conversation stands.
	codeHead = 8
	codeFoot = 56
	// codeNumberEnd is the room before a number of a line, and codeNumbers the
	// digits a column of numbers has room for at least.
	codeNumberEnd = 10
	codeNumbers   = 2
	// fileHead is the height of the line that names a file over its lines.
	fileHead = 40
	// markWide is the width of the bar at the start of a line with a comment.
	markWide = 3
)

// lineSigns are the sign, its ink and the ground of a line that changed.
var lineSigns = map[diffKind]struct {
	sign   string
	ink    s.Color
	ground s.Color
}{
	diffAdded:   {"+", colors.ok, colors.okSoft},
	diffRemoved: {"−", colors.bad, colors.badSoft},
}

// codeList draws lines of code: a whole file, or what changed in one file or more.
type codeList struct {
	// rows are what it draws. A binding that calls it follows them.
	rows func() []deskRow
	// wraps says that a line wider than its column goes on under itself, as it
	// always does in two columns, which pairs says there are, and beside comments.
	wraps, pairs bool
	// at is the line that is marked, which the list opens at, or 0.
	at int
	// seek is the line it goes to as its rows come, or none.
	seek lineSpot
	// notes are the comments on the lines, nil where they take none.
	notes *deskNotes
	// place is where it is scrolled.
	place *ui.ScrollState
	// head builds what stands at the end of the line that names a file.
	head func(path string)
	// sticky says that its lines are of more files than one, whose names stay in view.
	sticky bool

	list    *ui.ListElement[deskRow, rowKey]
	view    ui.Reader[ui.Size]
	inks    fileInks
	gutters ui.Reader[diffGutters]
}

// diffGutters are the widths of the two columns of numbers, zero for one that
// holds none.
type diffGutters struct{ before, after float32 }

// guttersOf are the columns of numbers that rows need.
func guttersOf(rows []deskRow) diffGutters {
	var before, after int
	for _, r := range rows {
		before, after = max(before, r.before), max(after, r.after)
	}
	wide := func(most int) float32 {
		if most == 0 {
			return 0
		}
		return codeNumberEnd + textWidth(strconv.Itoa(max(most, codeLeastNumber)), sizeCaption)
	}
	return diffGutters{wide(before), wide(after)}
}

// codeLeastNumber is the number whose digits a column has room for at least.
const codeLeastNumber = 10

// fileInks color the lines of the files of a list, each in its language.
type fileInks struct {
	langs map[string]*syntax.Language
}

// of are the runs of a line in the colors of the language of its file.
func (f *fileInks) of(path string, l codeLine) []ui.Span {
	lang, known := f.langs[path]
	if !known {
		if f.langs == nil {
			f.langs = map[string]*syntax.Language{}
		}
		lang = syntax.LanguageFor(path)
		f.langs[path] = lang
	}
	return sourceLine{state: l.state, text: l.text}.spans(lang, codeColors())
}

// build builds the list, which fills the room its column leaves.
func (l *codeList) build() {
	l.gutters = ui.NewMemo(func() diffGutters { return guttersOf(l.rows()) })
	l.notes.follow(l.rows, l.tallOf)
	list := ui.List(func() []deskRow { return l.notes.under(l.rows()) }, deskRow.key, func(r deskRow, _ ui.ListRow) { l.row(r) })
	l.list, l.view = list, list.Size()
	list.EstimatedRowHeight(codePitch).RowStyle(s.Width(s.Fill)).Selectable()
	if !l.wraps {
		wide := ui.NewMemo(func() float32 { return l.widest(l.rows()) })
		list.RowWidth(func() float64 { return float64(wide.Get()) })
	}
	if l.sticky {
		list.Header(func(r deskRow) bool { return r.kind == deskFile })
	}
	list.Label("Source").Style(s.Grow(1), s.MinHeight(0), s.Padding(l.over(), 0, codeFoot, 0)).TrackScroll(l.place)
	list.Keep(func() []int { return l.notes.kept(ui.Untrack(l.rows)) })
	if l.at > 0 {
		rows := ui.Untrack(func() []deskRow { return l.notes.under(l.rows()) })
		if i := slices.IndexFunc(rows, func(r deskRow) bool { return r.after == l.at }); i >= 0 {
			list.ScrollTo(i, s.Center)
		}
	}
	ui.Watch(func() bool { return l.rowOf(l.seek) >= 0 }, func(found, _ bool) {
		if found {
			list.ScrollTo(l.rowOf(l.seek), s.Center)
		}
	})
}

// over is the room over the first line, which a list of files has none of, since the
// name of a file holds on to the top.
func (l *codeList) over() float32 {
	if l.sticky {
		return 0
	}
	return codeHead
}

// rowOf is where the row of a line is in the list, or -1. A binding that calls it
// follows the rows.
func (l *codeList) rowOf(spot lineSpot) int {
	if spot == (lineSpot{}) {
		return -1
	}
	return slices.IndexFunc(l.notes.under(l.rows()), func(r deskRow) bool { return slices.Contains(r.spots(), spot) })
}

// toFile scrolls to the line that names a file.
func (l *codeList) toFile(path string) {
	rows := ui.Untrack(func() []deskRow { return l.notes.under(l.rows()) })
	if i := slices.IndexFunc(rows, func(r deskRow) bool { return r.kind == deskFile && r.path == path }); i >= 0 {
		l.list.ScrollTo(i, s.Start)
	}
}

// widest is the room that the widest line in one column takes.
func (l *codeList) widest(rows []deskRow) float32 {
	text, most := "", 0
	for _, r := range rows {
		if columns := columnsIn(r.line.text); columns > most {
			text, most = r.line.text, columns
		}
	}
	numbers := guttersOf(rows)
	return numbers.before + numbers.after + codeSign + ui.ShapeText(text, sourceFont, 0).Width + codeEnd
}

func tabsIn(text string) int {
	n := 0
	for _, r := range text {
		if r == '\t' {
			n++
		}
	}
	return n
}

// row builds one row.
func (l *codeList) row(r deskRow) {
	switch r.kind {
	case deskFile:
		l.fileHead(r)
	case deskWords, deskGap:
		words := r.words
		if r.kind == deskGap {
			words = "···"
		}
		ui.Row().Style(s.Height(codePitch), s.Padding(0, inspectionPad-edgeGap)).Children(func() { label(words) })
	case deskComment:
		l.notes.row(r.line, func() (left, width float32) { return l.columnOf(r.line.spot) })
	case deskPair:
		ui.Row().Style(s.Align(s.Stretch), l.notes.over(r)).Children(func() {
			l.side(r.path, r.before, l.gutters.Get().before, r.left)
			ui.Box().Style(s.Width(1), s.NoShrink(true), s.Background(colors.line))
			l.side(r.path, r.after, l.gutters.Get().after, r.line)
			l.notes.marginOf(r, l.view, l.place)
		})
	case deskLine:
		l.line(r)
	}
}

// tallOf is about how high a row is, from the number of its letters: they are all of one
// width.
func (l *codeList) tallOf(r deskRow) float32 {
	if r.kind == deskFile {
		return fileHead
	}
	if !l.wraps {
		return codePitch
	}
	gutters := l.gutters.Get()
	room, most := l.view.Get().Width-l.notes.beside(), columnsIn(r.line.text)
	if l.pairs {
		room, most = room/2-max(gutters.before, gutters.after), max(most, columnsIn(r.left.text))
	} else {
		room -= gutters.before + gutters.after
	}
	each := max(1, (room-codeSign-codeEnd)/ui.ShapeText("0", sourceFont, 0).Width)
	return codePitch * max(1, float32(math.Ceil(float64(float32(most)/each))))
}

// columnsIn is how many letters wide a line is, with its tabs as the source shows them.
func columnsIn(text string) int { return columnsOf([]rune(text)) + (sourceTab-1)*tabsIn(text) }

// columnOf is where the column of a line starts and how wide it is, as much of it as
// is in view.
func (l *codeList) columnOf(spot lineSpot) (left, width float32) {
	left, width = l.place.X(), l.view.Get().Width
	if l.pairs {
		width /= 2
		if !spot.old {
			left += width
		}
	}
	return left, width
}

// fileHead names the file that the lines under it are of.
func (l *codeList) fileHead(r deskRow) {
	ui.Row().Style(s.Height(fileHead), s.Padding(0, inspectionPad/2, 0, inspectionPad-edgeGap), s.Gap(gapTight), s.Background(colors.canvas)).Children(func() {
		if r.n > 0 {
			ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(0), s.Height(1), s.Background(colors.line))
		}
		l.head(r.path)
	})
}

// line builds a line in one column, with its numbers on both sides.
func (l *codeList) line(r deskRow) {
	row := ui.Row().Group().Style(s.MinHeight(codePitch), s.Align(s.Start), l.ground(r.line), l.notes.over(r))
	if l.at > 0 && r.after == l.at {
		row.Label("Line " + strconv.Itoa(l.at)).Style(s.Background(colors.foundNow))
	}
	row.Children(func() {
		l.notes.bar(r.line.spot)
		numberCell(r.before, l.gutters.Get().before)
		numberCell(r.after, l.gutters.Get().after)
		l.sign(r.line)
		l.code(r.path, r.line)
		l.notes.marginOf(r, l.view, l.place)
	})
}

// side builds one side of a pair. A side with no line is a quiet ground.
func (l *codeList) side(path string, no int, gutter float32, line codeLine) {
	half := ui.Row().Group().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.MinHeight(codePitch), s.Align(s.Start), s.Overflow(s.Clip), l.ground(line))
	if !line.there() {
		half.Style(s.Background(colors.fill))
		return
	}
	half.Children(func() {
		l.notes.bar(line.spot)
		numberCell(no, gutter)
		l.sign(line)
		l.code(path, line)
	})
}

// ground is the ground of a line that changed.
func (l *codeList) ground(line codeLine) s.Attr {
	if of, changed := lineSigns[line.kind]; changed && line.there() {
		return s.Background(of.ground)
	}
	return s.Of()
}

// code builds the text of a line in the colors of its language.
func (l *codeList) code(path string, line codeLine) {
	text := ui.Spans(func() []ui.Span { return l.inks.of(path, line) }).Style(sourceFont, s.LineHeight(float32(codePitch)/sizeCode), s.TextColor(colors.text))
	if l.wraps {
		text.Style(s.SingleLine(false), s.BreakAll(true), s.Grow(1), s.Basis(0), s.MinWidth(0), s.Margin(0, codeEnd, 0, 0))
		return
	}
	text.Style(s.NoShrink(true))
}

// sign builds the column between the number of a line and its text: the sign of a
// change, or a bar where the whole file shows and the line changed. The button that
// adds a comment takes its place under the pointer.
func (l *codeList) sign(line codeLine) {
	of := lineSigns[line.kind]
	ui.Row().Style(s.Width(codeSign), s.Height(codePitch), s.NoShrink(true), s.Justify(s.Center), s.Align(s.Center)).Children(func() {
		switch {
		case line.marked:
			ui.Box().Style(s.Position(s.Absolute), s.Left(markWide), s.Top(0), s.Width(markWide), s.Height(codePitch), s.Background(colors.ok))
		case of.sign != "":
			ui.Text(of.sign).Style(sourceFont, s.TextColor(of.ink)).Unselectable()
		}
		l.notes.adder(line)
	})
}

// numberCell builds the number of a line in its column, which stays empty where
// the side has no such line.
func numberCell(n int, width float32) {
	if width == 0 {
		return
	}
	text := ""
	if n > 0 {
		text = strconv.Itoa(n)
	}
	cell(text, width, colors.muted).Style(s.FontSize(sizeCaption), s.LineHeight(float32(codePitch)/sizeCaption)).Unselectable()
}
