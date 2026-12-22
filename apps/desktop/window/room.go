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

// MinSize is the smallest size of the window at the zoom the person chose,
// which leaves room for Stop beside the Overview.
func (a *App) MinSize() (width, height int) {
	zoom := float64(a.prefs.Peek().Zoom)
	return max(minWidth, int(math.Ceil(zoom*(overviewWidth+1+roomStop)))), minHeight
}

// followRoom zooms the window as the person chose, takes the keys that
// zoom it, and reads the room its content has.
func (a *App) followRoom() {
	c := ui.Current()
	zoom := ui.NewMemo(func() float32 { return a.prefs.Get().Zoom })
	ui.Effect(func() { c.SetZoom(zoom.Get()) })
	ui.Watch(zoom.Get, func(float32, float32) {
		if a.cfg.SetMinSize != nil {
			a.cfg.SetMinSize(a.MinSize())
		}
	})
	a.keys["zoom_in"].bind(a.ZoomIn)
	a.keys["zoom_out"].bind(a.ZoomOut)
	a.keys["actual_size"].bind(a.ActualSize)
	a.room = c.Size()
	a.squeezed = ui.NewMemoFunc(a.squeezedCards, slices.Equal[[]string])
	ui.Watch(a.narrow, func(narrow, _ bool) {
		if !narrow {
			a.sideNarrow.Set(false)
		}
	})
}

// ZoomIn draws the whole window a step larger. It is what the menu's Zoom
// In does, which takes Cmd+= before the window on macOS, whatever has the
// focus.
func (a *App) ZoomIn() { a.zoomTo(zoomNext(a.prefs.Peek().Zoom, 1)) }

// ZoomOut draws the whole window a step smaller. It is what the menu's
// Zoom Out does.
func (a *App) ZoomOut() { a.zoomTo(zoomNext(a.prefs.Peek().Zoom, -1)) }

// ActualSize draws the window at its size. It is what the menu's Actual
// Size does.
func (a *App) ActualSize() { a.zoomTo(1) }

// zoomTo zooms the window to z and keeps it.
func (a *App) zoomTo(z float32) {
	p := a.prefs.Peek()
	if p.Zoom == z {
		return
	}
	p.Zoom = z
	a.setPrefs(p)
}

// narrow reports whether the window has too little room for the sidebar
// beside the conversation and the Overview that shows. A binding that calls
// it follows the window's size and zoom.
func (a *App) narrow() bool {
	if a.room == nil {
		return false
	}
	need := float32(sidebarWidth + 1 + roomConversation)
	if a.overviewShown.Get() && a.pane() == paneBody {
		need += overviewWidth + 1
	}
	w := a.room.Get().Width
	return w > 0 && w < need
}

// low reports whether the window is too low for the cards over the
// composer to stand open.
func (a *App) low() bool {
	if a.room == nil {
		return false
	}
	h := a.room.Get().Height
	return h > 0 && h < roomLow
}

// sideShown reports whether the sidebar shows: as the person chose while
// the window has room for it, and while it is narrow only once they ask
// for it there.
func (a *App) sideShown() bool {
	if a.narrow() {
		return a.sideNarrow.Get()
	}
	return !a.sidebarHidden.Get()
}

// crowded reports whether the window has too little room for both side panes
// at once.
func (a *App) crowded() bool {
	if a.room == nil {
		return false
	}
	w := a.room.Get().Width
	return w > 0 && w < sidebarWidth+1+roomLeast+1+overviewWidth
}

// overviewYields reports whether the Overview the person opened gives its
// place to the sidebar they asked for since. It comes back as the sidebar
// goes.
func (a *App) overviewYields() bool {
	return a.overviewShown.Get() && a.sideNarrow.Get() && a.crowded()
}

// overviewSeen reports whether the Overview stands beside the conversation.
func (a *App) overviewSeen() bool { return a.overviewShown.Get() && !a.overviewYields() }

// openOverview shows the Overview, in the sidebar's place when there is no
// room for both.
func (a *App) openOverview() {
	if ui.Untrack(a.crowded) {
		a.sideNarrow.Set(false)
	}
	a.overviewShown.Set(true)
}

// Keep the source card in view on return from inspection, including MCP Settings.
func (a *App) overviewMounted() bool {
	pane := a.pane()
	return a.overviewShown.Get() && (pane == paneBody || pane == paneContext || pane == paneSettings && a.settingsPage.Get() == pageMCP)
}

// folded reports whether a card stands at its small size, whatever size the
// person gave it: over the composer for want of room, and the progress for want
// of a plan.
func (a *App) folded(c CardPref) bool {
	return a.smallOnly(c) || c.Place == placeComposer && a.isSqueezed(c.Name)
}

// smallOnly reports whether a card has no other size than the small one for
// now. One that only gave way to others has, and opens when the person asks.
func (a *App) smallOnly(c CardPref) bool {
	return c.Place == placeComposer && a.low() || c.Name == cardProgress && a.planCleared()
}

func (a *App) isSqueezed(name string) bool {
	return a.squeezed != nil && slices.Contains(a.squeezed.Get(), name)
}

// squeezedCards are the large cards over the composer that stand as one line
// for now, since with all of them open the conversation and the composer would
// have no room. The last ones give way first, and the one that the person sized
// or put there last stays open the longest.
func (a *App) squeezedCards() []string {
	free, wide := a.room.Get().Height-headerHeight-roomReading, float32(columnWidth)
	var open []string
	var talls []float32
	tall := float32(0)
	for _, c := range a.arranged() {
		if c.Place != placeComposer || c.Size == cardSmall || !a.speaks(c.Name) {
			continue
		}
		open = append(open, c.Name)
		talls = append(talls, a.cardSize(c, wide).Height+overviewGap)
		tall += talls[len(talls)-1]
	}
	last := cmp.Or(a.lift.name.Get(), a.lift.kept.Get())
	var out []string
	for i, name := range slices.Backward(open) {
		if tall > free && name != last {
			out = append(out, name)
			tall -= talls[i]
		}
	}
	return out
}
