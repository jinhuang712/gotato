package window

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The sizes of the Overview pane, in points.
const (
	// overviewPad is the room around the pane's cards, and overviewGap the
	// room between two of them.
	overviewPad = 14
	overviewGap = 8
	// cardRow is the height of one line of a card.
	cardRow = 22
)

// overview builds the right pane: what code knows about the open
// conversation, with no token spent on it, in cards. A card shows once it has
// something to say.
func (a *App) overview(cv *conversation) {
	a.reloadMCP()
	ui.ScrollView().Hidden(func() bool { return a.pane() != paneBody || a.overviewYields() }).Style(s.Width(overviewWidth), s.NoShrink(true), s.Background(a.look.chrome)).Children(func() {
		ui.Column().Style(s.Padding(headerHeight, overviewPad, overviewPad, overviewPad), s.Gap(overviewGap)).Children(func() {
			if cv == nil {
				a.label("Nothing yet")
				return
			}
			a.cardsIn(placeSidebar)
		})
	})
}

// section builds one section of a page: a title and its lines under it. It
// has no ground and no edge.
func (a *App) section(title string, lines func()) ui.Element {
	return ui.Column().Children(func() {
		ui.Row().Style(s.Height(cardRow + 4)).Children(func() {
			ui.Text(title).Style(s.FontSize(sizeUI), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
		})
		lines()
	})
}

// pathMenu gives a row of a file the menu a right click opens: copy its
// path, and show it in Finder when the window can.
func (a *App) pathMenu(row ui.Element, path string) {
	c := ui.Current()
	a.contextMenu(row, func(m *letterMenu) {
		m.Item("Copy path", ui.KeyC).OnClick(func() { c.WriteClipboard(path) })
		if a.cfg.Reveal != nil {
			m.Item("Reveal in Finder", ui.KeyF).Icon(iconFolder).OnClick(func() { a.cfg.Reveal(path) })
		}
	})
}
