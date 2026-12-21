package window

import (
	"fmt"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The measures of a list of rows in a card, as of changed files or tasks, in
// points.
const (
	// fileRow is the height of one row, fileColumn the least width of a column
	// of rows, fileApart the room between two columns, and maxColumns the most
	// there are.
	fileRow    = 38
	fileColumn = 220
	fileApart  = 28
	maxColumns = 2
	// filesShown limits a card. The expanded list fills its window.
	filesShown   = 6
	expandedList = 0
	// filePad is how far the ground of a row reaches past its text, fileTop the
	// room over its name, and factTop over its icon and over its figures, which
	// stand level with the name.
	filePad = 6
	fileTop = 3
	factTop = 5
	// sizeFolder is the text under a row's name, and fileLine and folderLine
	// the heights of a line as a multiple of its text.
	sizeFolder = 11
	fileLine   = 1.35
	folderLine = 1.3
)

// fileColumns is how many columns of rows a width holds.
func fileColumns(wide float32) int {
	return max(1, min(maxColumns, int((wide+fileApart)/(fileColumn+fileApart))))
}

// filesHeight is the height of a list of so many rows in columns, with at most
// shown of them in view.
func filesHeight(rows, columns, shown int) float32 {
	return fileRow * float32((min(rows, shown)+columns-1)/columns)
}

// rowLine is one line of a list of rows: held rows in columns, or how many more
// a card counted than it named.
type rowLine[T any] struct {
	at      int
	rows    [maxColumns]T
	held    int
	columns int
	more    int
}

// lineup lays rows out in lines of so many columns, and after them a line that
// says how many more there are.
func lineup[T any](rows []T, more, columns int) []rowLine[T] {
	var out []rowLine[T]
	for part := range slices.Chunk(rows, columns) {
		line := rowLine[T]{at: len(out), held: len(part), columns: columns}
		copy(line.rows[:], part)
		out = append(out, line)
	}
	if more > 0 {
		out = append(out, rowLine[T]{at: len(out), more: more})
	}
	return out
}

// rowList builds the rows source reads, with how many more there are than it
// names, at most shown of them in view. More scroll, and fade toward an end
// with more. cell builds one row.
func rowList[T any](a *App, source func() ([]T, int), columns func() int, shown int, cell func(T)) {
	lines := func() []rowLine[T] {
		rows, more := source()
		return lineup(rows, more, columns())
	}
	pitch := float32(fileRow)
	if shown == expandedList {
		pitch += gapLoose
	}
	list := ui.List(lines, func(l rowLine[T]) int { return l.at }, func(l rowLine[T], _ ui.ListRow) { buildLine(a, l, cell) }).RowHeight(pitch)
	list.RowStyle(s.Width(s.Fill))
	list.Style(s.Margin(0, -filePad))
	if shown == expandedList {
		list.Style(s.Grow(1), s.MinHeight(0))
	} else {
		list.Style(s.NoShrink(true), s.Height(func() float32 {
			rows, _ := source()
			return filesHeight(len(rows), columns(), shown)
		}))
	}
	place := ui.NewScrollState()
	list.TrackScroll(place)
	fadeMore(list.Element, place, fileRow)
}

// buildLine builds one line of a list of rows.
func buildLine[T any](a *App, l rowLine[T], cell func(T)) {
	ui.Row().Style(s.Height(fileRow), s.Gap(fileApart-2*filePad)).Children(func() {
		if l.more > 0 {
			a.labelOf(func() string { return fmt.Sprintf("%d more", l.more) }).Style(s.Padding(0, filePad))
			return
		}
		for _, row := range l.rows[:l.held] {
			cell(row)
		}
		for range l.columns - l.held {
			ui.Spacer().Style(s.Basis(0))
		}
	})
}

// rowsBox builds the room under the title of a large card, and in it the list
// that list builds, which is given how many columns the room holds: two over
// the composer and one in the sidebar.
func (a *App) rowsBox(card string, list func(columns func() int)) {
	box := ui.Column().Style(s.Margin(filesOver, 0, 0, 0), s.NoShrink(true))
	size := box.Size()
	columns := ui.NewMemo(func() int {
		if wide := size.Get().Width; wide > 0 {
			return fileColumns(wide)
		}
		// Not laid out yet: the sidebar has room for one, and the composer for
		// two.
		if a.prefs.Get().card(card).Place == placeComposer {
			return maxColumns
		}
		return 1
	})
	box.Children(func() { list(columns.Get) })
}

// rowCell builds the button of one row of a card, with the ground the pointer
// fills it with: hover, or none for a row that does nothing. key names it
// among its siblings and label to a screen reader.
func (a *App) rowCell(key, label string, hover s.Attr) ui.Element {
	cell := ui.ButtonBase().Key(key).Label(label)
	return cell.Style(s.Height(fileRow), s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(gapLoose), s.Padding(0, filePad), s.Radius(radiusControl-cardPadX/2), s.Align(s.Start), s.Justify(s.Start), hover)
}

// rowText builds the name of a row in the color ink, and under it the text sub
// reads, with more as its look.
func (a *App) rowText(name string, ink s.Color, sub func() string, more s.Attr) {
	ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Padding(fileTop, 0, 0, 0)).Children(func() {
		ui.Text(name).Style(s.FontSize(sizeUI), s.LineHeight(fileLine), s.TextColor(ink), s.SingleLine(true)).TruncateMiddle()
		ui.Text(sub).Style(s.FontSize(sizeFolder), s.LineHeight(folderLine), s.TextColor(a.look.muted), s.SingleLine(true), more).TruncateMiddle()
	})
}

// In the expanded view only the row is present. Card size and placement
// belong to the card itself.
func (a *App) cardRowMenu(cell ui.Element, card string, items func(m *letterMenu)) {
	a.contextMenu(cell, func(m *letterMenu) {
		items(m)
		if !a.showsContext() {
			m.Separator()
			a.cardMenu(m, a.prefs.Peek().card(card))
		}
	})
}

// followRow keeps onRow at key while the pointer is on the cell of a row, until
// it leaves or the cell does.
func (a *App) followRow(cell ui.Element, key string) {
	left := func() {
		if a.onRow.Peek() == key {
			a.onRow.Set("")
		}
	}
	cell.OnHover(func(in bool) {
		if in {
			a.onRow.Set(key)
			return
		}
		left()
	})
	ui.OnCleanup(left)
}
