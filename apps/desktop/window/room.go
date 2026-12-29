package window

import (
	"math"
	"slices"

	"github.com/egoist/mygo/ui"
)

// zooms are the zooms the keys step through, from 80% to 200% of the
// window's size, as the toolkit steps a page.
var zooms = []float32{0.8, 0.9, 1, 1.1, 1.25, 1.5, 1.75, 2}

// The room the window keeps, in the points of its content, which a zoom
// makes fewer.
const (
	// roomConversation is the narrowest the conversation gets before the
	// sidebar folds to give it room.
	roomConversation = 560
	// roomLeast is the narrowest the conversation gets between both side
	// panes, which leaves room for Stop. With less, one pane shows at a time.
	roomLeast = 320
	// roomStop is the narrowest the conversation gets beside the Overview
	// alone, in the smallest window: Stop is still in reach.
	roomStop = 210
	// roomReading is the height the conversation and the composer keep under
	// the cards over the composer.
	roomReading = 300
	// roomLow is the height under which the cards over the composer
	// stand as one line, so that the conversation keeps room to be read.
	roomLow = 600
)

// zoomNext is the zoom after z in the direction of way, +1 for larger and
// -1 for smaller, or z itself at either end.
func zoomNext(z float32, way int) float32 {
	i, ok := slices.BinarySearch(zooms, z)
	switch {
	case way > 0 && ok && i+1 < len(zooms):
		return zooms[i+1]
	case way > 0 && !ok && i < len(zooms):
		return zooms[i]
	case way < 0 && i > 0:
		return zooms[i-1]
	}
	return z
}

// minWidth and minHeight are the smallest the window gets, in points.
const (
	minWidth  = 640
	minHeight = 480
)

// roomView is the room the window's content has, and which side panes show in
// it.
type roomView struct {
	prefs *preferences
	panes *panes
	// setMinSize takes the smallest size of the window as the zoom changes. It is
	// nil where there is no window to keep.
	setMinSize func(width, height int)
	// sidebarHidden and overviewShown say which side panes the person
	// chose to show, and sideNarrow whether they asked for the sidebar
	// while the window is too narrow for it (narrow).
	sidebarHidden *ui.Signal[bool]
	overviewShown *ui.Signal[bool]
	sideNarrow    *ui.Signal[bool]
	// size is the size of the window's content, which a zoom makes smaller, and
	// zero until follow reads it.
	size ui.Reader[ui.Size]
}

func newRoomView(prefs *preferences, over *panes, setMinSize func(width, height int)) roomView {
	return roomView{
		prefs: prefs, panes: over, setMinSize: setMinSize,
		sidebarHidden: ui.NewSignal(false), overviewShown: ui.NewSignal(false), sideNarrow: ui.NewSignal(false),
		size: ui.NewSignal(ui.Size{}),
	}
}

// under reports whether a room is smaller than what is needed. One that is not
// measured yet is not.
func under(have, need float32) bool { return have > 0 && have < need }

// MinSize is the smallest size of the window at the zoom the person chose,
// which leaves room for Stop beside the Overview.
func (a *App) MinSize() (width, height int) { return a.room.minSize() }

// minSize works out MinSize from the zoom.
func (r *roomView) minSize() (width, height int) {
	zoom := float64(r.prefs.Peek().Zoom)
	return max(minWidth, int(math.Ceil(zoom*(overviewWidth+1+roomStop)))), minHeight
}

// follow zooms the window as the person chose and reads the room its content
// has.
func (r *roomView) follow() {
	c := ui.Current()
	zoom := ui.NewMemo(func() float32 { return r.prefs.Get().Zoom })
	ui.Effect(func() { c.SetZoom(zoom.Get()) })
	ui.Watch(zoom.Get, func(float32, float32) {
		if r.setMinSize != nil {
			r.setMinSize(r.minSize())
		}
	})
	r.prefs.keys[shortcutZoomIn].bind(r.zoomIn)
	r.prefs.keys[shortcutZoomOut].bind(r.zoomOut)
	r.prefs.keys[shortcutActualSize].bind(r.actualSize)
	r.size = c.Size()
	ui.Watch(r.narrow, func(narrow, _ bool) {
		if !narrow {
			r.sideNarrow.Set(false)
		}
	})
}

// ZoomIn draws the whole window a step larger. It is what the menu's Zoom
// In does, which takes Cmd+= before the window on macOS, whatever has the
// focus.
func (a *App) ZoomIn() { a.room.zoomIn() }

// ZoomOut draws the whole window a step smaller. It is what the menu's
// Zoom Out does.
func (a *App) ZoomOut() { a.room.zoomOut() }

// ActualSize draws the window at its size. It is what the menu's Actual
// Size does.
func (a *App) ActualSize() { a.room.actualSize() }

func (r *roomView) zoomIn()     { r.zoomTo(zoomNext(r.prefs.Peek().Zoom, 1)) }
func (r *roomView) zoomOut()    { r.zoomTo(zoomNext(r.prefs.Peek().Zoom, -1)) }
func (r *roomView) actualSize() { r.zoomTo(1) }

// zoomTo zooms the window to z and keeps it.
func (r *roomView) zoomTo(z float32) {
	if r.prefs.Peek().Zoom != z {
		r.prefs.change(func(p *Prefs) { p.Zoom = z })
	}
}

// narrow reports whether the window has too little room for the sidebar
// beside the conversation and the Overview that shows. A binding that calls
// it follows the window's size and zoom.
func (r *roomView) narrow() bool {
	need := float32(sidebarWidth + 1 + roomConversation)
	if r.overviewShown.Get() && r.panes.shown() == paneBody {
		need += overviewWidth + 1
	}
	return under(r.size.Get().Width, need)
}

// low reports whether the window is too low for the cards over the
// composer to stand open.
func (r *roomView) low() bool {
	return under(r.size.Get().Height, roomLow)
}

// freeOverComposer is how high the cards over the composer may stand together, so
// that the conversation and the composer keep their room. A window that is not
// measured yet has room for all.
func (r *roomView) freeOverComposer() float32 {
	tall := r.size.Get().Height
	if tall == 0 {
		return math.MaxFloat32
	}
	return tall - headerHeight - roomReading
}

const (
	// dockOuterGap reserves the header, dock bottom padding, and column gaps.
	dockOuterGap = headerHeight + dockFoot + 2*gapLoose
	// composerMinChrome is the fallback non-field composer height before first layout.
	composerMinChrome = composerPadTop + composerPadFoot + gapLoose + sendSize
)

// dockNoticesCap returns the max height for the combined notice and queue stack
// above the composer so long errors, dropped lines, and deep queues never push
// Stop or the composer off-screen.
func (r *roomView) dockNoticesCap(chrome, cardsH, folderH float32) float32 {
	tall := r.size.Get().Height
	if tall == 0 {
		return math.MaxFloat32
	}
	if chrome <= 0 {
		chrome = composerMinChrome
	}
	return max(0, tall-dockOuterGap-folderH-cardsH-chrome-composerRow)
}

// sideShown reports whether the sidebar shows: as the person chose while
// the window has room for it, and while it is narrow only once they ask
// for it there.
func (r *roomView) sideShown() bool {
	if r.narrow() {
		return r.sideNarrow.Get()
	}
	return !r.sidebarHidden.Get()
}

// crowded reports whether the window has too little room for both side panes
// at once.
func (r *roomView) crowded() bool {
	return under(r.size.Get().Width, sidebarWidth+1+roomLeast+1+overviewWidth)
}

// overviewYields reports whether the Overview the person opened gives its
// place to the sidebar they asked for since. It comes back as the sidebar
// goes.
func (r *roomView) overviewYields() bool {
	return r.overviewShown.Get() && r.sideNarrow.Get() && r.crowded()
}

// overviewSeen reports whether the Overview stands beside the conversation.
func (r *roomView) overviewSeen() bool { return r.overviewShown.Get() && !r.overviewYields() }

// openOverview shows the Overview, in the sidebar's place when there is no
// room for both.
func (r *roomView) openOverview() {
	if ui.Untrack(r.crowded) {
		r.sideNarrow.Set(false)
	}
	r.overviewShown.Set(true)
}

// closeOverview hides the Overview.
func (r *roomView) closeOverview() { r.overviewShown.Set(false) }

// toggleSidebar shows or hides the sidebar. While the window is too narrow for
// it, the choice lasts until the window has room again.
func (r *roomView) toggleSidebar() {
	choice := r.sidebarHidden
	if ui.Untrack(r.narrow) {
		choice = r.sideNarrow
	}
	choice.Set(!choice.Peek())
}

// overviewMounted reports whether the Overview is made. It stays so, unseen,
// under an expanded card and the MCP servers, which its card leads to, so that
// the card is where it was on the way back.
func (r *roomView) overviewMounted() bool {
	shown := r.panes.shown()
	return r.overviewShown.Get() && (shown == paneBody || shown == paneInspection || r.panes.onPage(pageMCP))
}
