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
	a.mcp.reloadMCP()
	ui.ScrollView().Hidden(func() bool { return a.panes.shown() != paneBody || a.room.overviewYields() }).Style(s.Width(overviewWidth), s.NoShrink(true), s.Background(a.look.chrome)).Children(func() {
		ui.Column().Style(s.Padding(headerHeight, overviewPad, overviewPad, overviewPad), s.Gap(overviewGap)).Children(func() {
			if cv == nil {
				a.label("Nothing yet")
				return
			}
			a.cards.cardsIn(placeSidebar)
		})
	})
}

// pathMenu gives a row of a file the menu a right click opens: copy its
// path, and show it in Finder when the window can.
func (h *handing) pathMenu(row ui.Element, path string) {
	a := h.a
	c := ui.Current()
	a.popups.contextMenu(row, func(m *letterMenu) {
		m.Item("Copy path", ui.KeyC).OnClick(func() { c.WriteClipboard(path) })
		if a.cfg.Reveal != nil {
			m.Reveal(func() { a.cfg.Reveal(path) })
		}
	})
}
