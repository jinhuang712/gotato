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
)

// overview builds the right pane: what code knows about the open
// conversation, with no token spent on it, in cards. A card shows once it has
// something to say, and the readings always.
func (a *App) overview() {
	a.mcp.list.reload()
	ui.ScrollView().Hidden(func() bool { return a.panes.shown() != paneBody || a.room.overviewYields() }).Style(s.Width(overviewWidth), s.NoShrink(true), s.Background(colors.chrome)).Children(func() {
		ui.Column().Style(s.Padding(headerHeight, overviewPad, overviewPad, overviewPad), s.Gap(overviewGap)).Children(func() {
			a.cards.cardsIn(placeSidebar)
		})
	})
}
