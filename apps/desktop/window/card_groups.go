package window

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The measures of a page that lists rows in groups, in points.
const (
	// pageRow is the height of a row of one line, and groupsApart the room over
	// the heading of every group but the first. sideMost is the most that the
	// text at the end of a row takes of it, in percent.
	pageRow     = 32
	groupsApart = 30
	sideMost    = 50
)

// rowGroup is a group of rows on a page: its name, how many it counts, and its
// rows.
type rowGroup[T comparable] struct {
	name  string
	count int
	rows  []T
}

// groupLine is one line of a page of groups: the heading of a group, or one of
// its rows. The key names it among the lines, and over is the room over a
// heading.
type groupLine[T comparable] struct {
	key    string
	head   bool
	over   float32
	name   string
	count  int
	member T
}

// groupLines lays the groups out in lines, and leaves out a group with no rows.
func groupLines[T comparable](groups []rowGroup[T], key func(T) string) []groupLine[T] {
	var out []groupLine[T]
	for _, g := range groups {
		if len(g.rows) == 0 {
			continue
		}
		over := float32(0)
		if len(out) > 0 {
			over = groupsApart
		}
		out = append(out, groupLine[T]{key: g.name, head: true, over: over, name: g.name, count: g.count})
		for _, row := range g.rows {
			out = append(out, groupLine[T]{key: g.name + "-" + key(row), member: row})
		}
	}
	return out
}

// groupList builds the rows of a page under the headings of their groups. It
// makes the lines in view, scrolls to the others, and fades toward an end with
// more. key names a row in its group, and cell builds it.
func groupList[T comparable](a *App, groups func() []rowGroup[T], key func(T) string, cell func(T)) {
	list := ui.List(func() []groupLine[T] { return groupLines(groups(), key) }, func(l groupLine[T]) string { return l.key }, func(l groupLine[T], _ ui.ListRow) {
		if l.head {
			a.rowsHead(l.name, l.count, l.over)
			return
		}
		ui.Row().Children(func() { cell(l.member) })
	}).EstimatedRowHeight(pageRow)
	list.RowStyle(s.Width(s.Fill))
	list.Style(s.Margin(0, -filePad), s.Grow(1), s.MinHeight(0))
	place := ui.NewScrollState()
	list.TrackScroll(place)
	fadeMore(list.Element, place, fileRow)
}

// rowsHead builds the heading of a group, with so much room over it: its name,
// and its count at the end.
func (a *App) rowsHead(name string, count int, over float32) {
	ui.Column().Style(s.Padding(over, filePad, 0, filePad)).Children(func() {
		contextHead(name, func() { a.figures(fmt.Sprint(count), a.look.muted) })
	})
}
