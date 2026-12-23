package window

import (
	"cmp"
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

// roomView is the room the window's content has, and what of the side panes
// and the cards shows in it.
type roomView struct {
	// a is the App the room belongs to.
	a *App
	// sidebarHidden and overviewShown say which side panes the person
	// chose to show, and sideNarrow whether they asked for the sidebar
	// while the window is too narrow for it (narrow).
	sidebarHidden *ui.Signal[bool]
	overviewShown *ui.Signal[bool]
	sideNarrow    *ui.Signal[bool]
	// size is the size of the window's content, which a zoom makes smaller. It
	// is nil until followRoom reads it.
	size ui.Reader[ui.Size]
	// squeezed are the cards over the composer that stand as one line for want
	// of room. It is nil until followRoom reads the room.
	squeezed *ui.Memo[[]string]
}

func newRoomView(a *App) roomView {
	return roomView{a: a, sidebarHidden: ui.NewSignal(false), overviewShown: ui.NewSignal(false), sideNarrow: ui.NewSignal(false)}
}

// MinSize is the smallest size of the window at the zoom the person chose,
// which leaves room for Stop beside the Overview.
func (a *App) MinSize() (width, height int) { return a.room.minSize() }

// minSize works out MinSize from the zoom.
func (r *roomView) minSize() (width, height int) {
	zoom := float64(r.a.prefs.Peek().Zoom)
	return max(minWidth, int(math.Ceil(zoom*(overviewWidth+1+roomStop)))), minHeight
}

// followRoom zooms the window as the person chose, takes the keys that
// zoom it, and reads the room its content has.
func (r *roomView) followRoom() {
	c := ui.Current()
	zoom := ui.NewMemo(func() float32 { return r.a.prefs.Get().Zoom })
	ui.Effect(func() { c.SetZoom(zoom.Get()) })
	ui.Watch(zoom.Get, func(float32, float32) {
		if r.a.cfg.SetMinSize != nil {
			r.a.cfg.SetMinSize(r.minSize())
		}
	})
	r.a.prefs.keys[shortcutZoomIn].bind(r.a.ZoomIn)
	r.a.prefs.keys[shortcutZoomOut].bind(r.a.ZoomOut)
	r.a.prefs.keys[shortcutActualSize].bind(r.a.ActualSize)
	r.size = c.Size()
	r.squeezed = ui.NewMemoFunc(r.squeezedCards, slices.Equal[[]string])
	ui.Watch(r.narrow, func(narrow, _ bool) {
		if !narrow {
			r.sideNarrow.Set(false)
		}
	})
}

// ZoomIn draws the whole window a step larger. It is what the menu's Zoom
// In does, which takes Cmd+= before the window on macOS, whatever has the
// focus.
func (a *App) ZoomIn() { a.room.zoomTo(zoomNext(a.prefs.Peek().Zoom, 1)) }

// ZoomOut draws the whole window a step smaller. It is what the menu's
// Zoom Out does.
func (a *App) ZoomOut() { a.room.zoomTo(zoomNext(a.prefs.Peek().Zoom, -1)) }

// ActualSize draws the window at its size. It is what the menu's Actual
// Size does.
func (a *App) ActualSize() { a.room.zoomTo(1) }

// zoomTo zooms the window to z and keeps it.
func (r *roomView) zoomTo(z float32) {
	if r.a.prefs.Peek().Zoom != z {
		r.a.prefs.change(func(p *Prefs) { p.Zoom = z })
	}
}

// narrow reports whether the window has too little room for the sidebar
// beside the conversation and the Overview that shows. A binding that calls
// it follows the window's size and zoom.
func (r *roomView) narrow() bool {
	if r.size == nil {
		return false
	}
	need := float32(sidebarWidth + 1 + roomConversation)
	if r.overviewShown.Get() && r.a.panes.shown() == paneBody {
		need += overviewWidth + 1
	}
	w := r.size.Get().Width
	return w > 0 && w < need
}

// low reports whether the window is too low for the cards over the
// composer to stand open.
func (r *roomView) low() bool {
	if r.size == nil {
		return false
	}
	h := r.size.Get().Height
	return h > 0 && h < roomLow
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
	if r.size == nil {
		return false
	}
	w := r.size.Get().Width
	return w > 0 && w < sidebarWidth+1+roomLeast+1+overviewWidth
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

// overviewMounted reports whether the Overview is made. It stays so, unseen,
// under an expanded card and the MCP servers, which its card leads to, so that
// the card is where it was on the way back.
func (r *roomView) overviewMounted() bool {
	shown := r.a.panes.shown()
	return r.overviewShown.Get() && (shown == paneBody || shown == paneInspection || r.a.panes.onPage(pageMCP))
}

// folded reports whether a card stands at its small size, whatever size the
// person gave it: over the composer for want of room, and the progress for want
// of a plan.
func (r *roomView) folded(c CardPref) bool {
	return r.smallOnly(c) || c.Place == placeComposer && r.isSqueezed(c.Name)
}

// smallOnly reports whether a card has no other size than the small one for
// now. One that only gave way to others has, and opens when the person asks.
func (r *roomView) smallOnly(c CardPref) bool {
	return c.Place == placeComposer && r.low() || c.Name == cardProgress && r.a.convs.planCleared()
}

func (r *roomView) isSqueezed(name string) bool {
	return r.squeezed != nil && slices.Contains(r.squeezed.Get(), name)
}

// squeezedCards are the large cards over the composer that stand as one line
// for now, since with all of them open the conversation and the composer would
// have no room. The last ones give way first, and the one that the person sized
// or put there last stays open the longest.
func (r *roomView) squeezedCards() []string {
	free, wide := r.size.Get().Height-headerHeight-roomReading, float32(columnWidth)
	var open []string
	var talls []float32
	tall := float32(0)
	for _, c := range r.a.lift.arranged() {
		if c.Place != placeComposer || c.Size == cardSmall || !r.a.cards.speaks(c.Name) {
			continue
		}
		open = append(open, c.Name)
		talls = append(talls, r.a.cards.cardSize(c, wide).Height+overviewGap)
		tall += talls[len(talls)-1]
	}
	last := cmp.Or(r.a.lift.name.Get(), r.a.lift.kept.Get())
	var out []string
	for i, name := range slices.Backward(open) {
		if tall > free && name != last {
			out = append(out, name)
			tall -= talls[i]
		}
	}
	return out
}
