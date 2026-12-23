package window

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The measures of a list of rows in a card, as of changed files or tasks, in
// points.
const (
	// listRow is the height of one row, listColumn the least width of a column
	// of rows, listApart the room between two columns, and listColumnsMost the most
	// there are.
	listRow         = 38
	listColumn      = 220
	listApart       = 28
	listColumnsMost = 2
	// listShown limits a card. The expanded list fills its window.
	listShown = 6
	listWhole = 0
	// listPad is how far the ground of a row reaches past its text, nameTop the
	// room over its name, and factTop over its icon and over its figures, which
	// stand level with the name.
	listPad = 6
	nameTop = 3
	factTop = 5
	// sizeUnder is the text under a row's name, and nameLine and underLine
	// the heights of a line as a multiple of its text.
	sizeUnder = 11
	nameLine  = 1.35
	underLine = 1.3
)

// listColumns is how many columns of rows a width holds.
func listColumns(wide float32) int {
	return max(1, min(listColumnsMost, int((wide+listApart)/(listColumn+listApart))))
}

// listHeight is the height of a list of so many rows in columns, with at most
// shown of them in view.
func listHeight(rows, columns, shown int) float32 {
	return listRow * float32((min(rows, shown)+columns-1)/columns)
}

// rowLine is one line of a list of rows: held rows in columns.
type rowLine[T any] struct {
	at      int
	rows    [listColumnsMost]T
	held    int
	columns int
}

// lineup lays rows out in lines of so many columns.
func lineup[T any](rows []T, columns int) []rowLine[T] {
	var out []rowLine[T]
	for part := range slices.Chunk(rows, columns) {
		line := rowLine[T]{at: len(out), held: len(part), columns: columns}
		copy(line.rows[:], part)
		out = append(out, line)
	}
	return out
}

// rowList builds the rows source reads, at most shown of them in view. More
// scroll, and fade toward an end with more. cell builds one row.
func rowList[T any](source func() []T, columns func() int, shown int, cell func(T)) {
	lines := func() []rowLine[T] { return lineup(source(), columns()) }
	pitch := float32(listRow)
	if shown == listWhole {
		pitch += gapLoose
	}
	list := ui.List(lines, func(l rowLine[T]) int { return l.at }, func(l rowLine[T], _ ui.ListRow) { buildLine(l, cell) }).RowHeight(pitch)
	list.RowStyle(s.Width(s.Fill))
	list.Style(s.Margin(0, -listPad))
	if shown == listWhole {
		list.Style(s.Grow(1), s.MinHeight(0))
	} else {
		list.Style(s.NoShrink(true), s.Height(func() float32 { return listHeight(len(source()), columns(), shown) }))
	}
	place := ui.NewScrollState()
	list.TrackScroll(place)
	fadeMore(list.Element, place, listRow)
}

// buildLine builds one line of a list of rows.
func buildLine[T any](l rowLine[T], cell func(T)) {
	ui.Row().Style(s.Height(listRow), s.Gap(listApart-2*listPad)).Children(func() {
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
func (v *cardsView) rowsBox(card string, list func(columns func() int)) {
	box := ui.Column().Style(s.Margin(listOver, 0, 0, 0), s.NoShrink(true))
	size := box.Size()
	columns := ui.NewMemo(func() int {
		if wide := size.Get().Width; wide > 0 {
			return listColumns(wide)
		}
		// Not laid out yet: the sidebar has room for one, and the composer for
		// two.
		if v.a.prefs.Get().card(card).Place == placeComposer {
			return listColumnsMost
		}
		return 1
	})
	box.Children(func() { list(columns.Get) })
}

// cardRowMenu gives a row of a card the menu of its items, and under them those
// of the card, which a row on the card's page has none of.
func (v *cardsView) cardRowMenu(cell ui.Element, card string, items func(m *letterMenu)) {
	v.a.popups.contextMenu(cell, func(m *letterMenu) {
		items(m)
		if v.a.panes.shown() != paneInspection {
			m.Separator()
			v.cardMenu(m, v.a.prefs.Peek().card(card))
		}
	})
}

// followRow keeps onRow at key while the pointer is on the cell of a row, until
// it leaves or the cell does.
func (v *cardsView) followRow(cell ui.Element, key string) {
	left := func() {
		if v.onRow.Peek() == key {
			v.onRow.Set("")
		}
	}
	cell.OnHover(func(in bool) {
		if in {
			v.onRow.Set(key)
			return
		}
		left()
	})
	ui.OnCleanup(left)
}
