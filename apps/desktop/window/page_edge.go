package window

import (
	"math"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The sizes of the left edge of an expanded page, in points.
const (
	// edgeGap is the ground between the conversation and the page, which holds the
	// handle, and edgeReach how wide the handle takes the pointer.
	edgeGap   = 10
	edgeReach = 15
	// pageRead is the width a page keeps beside the conversation while the
	// conversation can give way, and pageLeast the narrowest it gets.
	pageRead  = 466
	pageLeast = overviewWidth
)

// edgeName is what assistive technology calls the handle.
const edgeName = "Conversation beside the page"

// edgeShares are the shares of the frame the conversation takes beside a page,
// and edgeUsual the one a double click opens, counted from 1.
var edgeShares = []float32{1.0 / 3, 5.0 / 12, 1.0 / 2}

const edgeUsual = 2

// pageEdge is the left edge of an expanded page. The page covers the conversation
// and the Overview, and the person drags the edge to see the conversation beside
// it.
type pageEdge struct {
	panes *panes
	// shown is how much of the conversation shows, 0 under a page that covers it.
	shown *ui.Animated
	// stop is where the edge rests: 0 at the start, then one of edgeShares.
	stop *ui.Signal[int]
	// held says the person holds the handle.
	held *ui.Signal[bool]
	// grip marks the edge of the page that is open.
	grip *resizeGrip
	// frame is what the conversation and the page share.
	frame ui.Element
	// then runs once the conversation shows, nil for nothing.
	then func()
}

func newPageEdge(panes *panes) pageEdge {
	return pageEdge{panes: panes, stop: ui.NewSignal(0), held: ui.NewSignal(false)}
}

// view builds the frame: the conversation, and an expanded page over it or beside
// it.
func (e *pageEdge) view(conversation, page func()) {
	e.shown = ui.NewAnimated(0, foldMotion)
	paged := e.panes.on(paneInspection)
	e.frame = ui.Row().Key("frame").Style(s.Grow(1), s.MinWidth(0), s.Align(s.Stretch))
	e.frame.Children(func() {
		// A conversation that is coming in or going keeps the width it can be read
		// at, and is cut off, so that its lines do not break anew all the way.
		ui.Row().Key("beside").Hidden(func() bool { return paged() && e.shown.Get() == 0 }).
			Style(s.Align(s.Stretch), s.Overflow(s.Clip), s.Dynamic(func() s.Attr {
				if !paged() {
					return s.Of(s.Grow(1), s.MinWidth(0))
				}
				return s.Of(s.Width(e.shown.Get()), s.NoShrink(true))
			})).Children(func() {
			ui.Column().Key("conversation").Style(s.Grow(1), s.Background(colors.canvas), s.Dynamic(func() s.Attr {
				if !paged() {
					return s.MinWidth(0)
				}
				return s.Of(s.MinWidth(e.least(e.frame.Size().Get().Width)), s.NoShrink(true))
			})).Children(conversation)
		})
		page()
	})
	e.follow()
}

// follow keeps the edge where it rests as the frame changes, and puts it back as
// the page goes.
func (e *pageEdge) follow() {
	c, size := ui.Current(), e.frame.Size()
	ui.Watch(size.Get, func(now, was ui.Size) {
		if now.Width != was.Width && !e.held.Peek() {
			e.shown.Jump(e.stops(now.Width)[e.stop.Peek()])
		}
	})
	ui.Watch(func() bool { return e.shown.Get() > 0 }, func(shows, _ bool) {
		if then := e.then; shows && then != nil {
			c.Post(then)
		}
		e.then = nil
	})
	ui.Watch(e.panes.on(paneInspection), func(paged, _ bool) {
		if !paged {
			e.held.Set(false)
			e.stop.Set(0)
			e.shown.Jump(0)
		}
	})
}

// room is how wide the frame is.
func (e *pageEdge) room() float32 { return e.frame.LayoutBounds().W }

// beyond is what a frame leaves the conversation beside a page of the width.
func beyond(frame, page float32) float32 { return frame - page - edgeGap - inspectionInset }

// least is the narrowest the conversation gets beside a page in a frame of the
// width: what it gets between both side panes, or less in the smallest window.
func (e *pageEdge) least(frame float32) float32 {
	return min(max(beyond(frame, pageRead), roomStop), roomLeast)
}

// stops are the widths of the conversation the edge rests at in a frame of the
// width, with 0 first.
func (e *pageEdge) stops(frame float32) []float32 {
	least := e.least(frame)
	most := max(least, beyond(frame, pageRead))
	stops := []float32{0}
	for _, share := range edgeShares {
		stops = append(stops, float32(math.Round(float64(min(max(frame*share, least), most)))))
	}
	return stops
}

// beside reports whether the conversation can be used beside a page. A binding
// that calls it follows the edge.
func (e *pageEdge) beside() bool { return e.panes.shown() == paneInspection && e.stop.Get() > 0 }

// rest sends the edge to one of its stops.
func (e *pageEdge) rest(stop int) {
	stops := e.stops(e.room())
	stop = min(max(stop, 0), len(stops)-1)
	e.stop.Set(stop)
	e.shown.Set(stops[stop])
}

// restNear sends the edge to the stop nearest to where it stands.
func (e *pageEdge) restNear() {
	at, best := e.shown.Peek(), 0
	stops := e.stops(e.room())
	for i, stop := range stops {
		if math.Abs(float64(stop-at)) < math.Abs(float64(stops[best]-at)) {
			best = i
		}
	}
	e.rest(best)
}

// reveal shows the conversation at its usual width, and runs then once it does: a field
// takes the focus only while it shows.
func (e *pageEdge) reveal(then func()) {
	e.then = then
	e.rest(edgeUsual)
}

// toggle shows the conversation at its usual width, or covers it again.
func (e *pageEdge) toggle() {
	if e.stop.Peek() > 0 {
		e.rest(0)
		return
	}
	e.rest(edgeUsual)
}

// edgeHandle is what the person drags: the gap before the page, with the grip of the
// edges of the window.
type edgeHandle struct {
	*pageEdge
	box  ui.Element
	size ui.Reader[ui.Size]
}

// handle builds the handle of the page.
func (e *pageEdge) handle() {
	e.grip = &resizeGrip{inset: edgeGap / 2.0}
	h := &edgeHandle{pageEdge: e, size: ui.Current().Size()}
	h.box = ui.Column().Key("page-edge").Focusable().FocusRing(false).Role(ui.RoleSplitter).Label(edgeName).
		Range(0, 1, func() float64 { return float64(e.stop.Get()) / float64(len(edgeShares)) }).
		Style(s.Position(s.Absolute), s.Left(0), s.Top(inspectionHeadTall), s.Bottom(0), s.Width(edgeReach), s.ZIndex(1), s.Cursor(s.CursorResizeEW)).
		Children(e.grip.view)
	h.box.OnPointerMove(h.hover).OnHover(func(in bool) {
		if !in {
			h.leave()
		}
	}).OnPointer(h.drag()).OnKey(e.key)
	h.box.Tooltip(func() string {
		if e.stop.Get() > 0 || e.held.Get() {
			return ""
		}
		return "Drag to see the conversation"
	}).TooltipPlacement(ui.Placement{Side: ui.SideRight, Align: s.Center, Offset: gapTight}).TooltipAtPointer(s.Vertical)
	ui.Watch(h.box.FocusVisible, func(_, _ bool) { h.leave() })
	ui.OnCleanup(e.grip.cancelHover)
}

// at is the edge of the page at a height of the handle.
func (h *edgeHandle) at(y float32) resizeEdge {
	return resizeEdge{x: -1, pin: float64(y * ui.Untrack(h.grip.ctx.Zoom))}
}

// hover follows the pointer over the handle. Where the page stands at the edge of the
// window, that edge shows its own grip.
func (h *edgeHandle) hover(x, y float32) {
	zoom, window, bounds := ui.Untrack(h.grip.ctx.Zoom), ui.Untrack(h.size.Get), h.box.LayoutBounds()
	points := func(v float32) float64 { return float64(v * zoom) }
	if resizeAt(points(bounds.X+x), points(bounds.Y+y), points(window.Width), points(window.Height)) != (resizeEdge{}) {
		h.grip.hover(resizeEdge{})
		return
	}
	h.grip.hover(h.at(y))
}

// leave takes the grip away, or puts it in the middle of the edge that the keyboard is on.
func (h *edgeHandle) leave() {
	if ui.Untrack(h.box.FocusVisible) {
		h.grip.show(h.at(h.box.LayoutBounds().H / 2))
		return
	}
	h.grip.hover(resizeEdge{})
}

// drag moves the edge with the pointer, and lets it go to the nearest stop.
func (h *edgeHandle) drag() func(ui.PointerEvent) {
	var grab float32
	return func(ev ui.PointerEvent) {
		switch {
		case ev.Kind == ui.PointerPress && ev.Button == 0 && ev.Clicks == 2:
			h.toggle()
		case ev.Kind == ui.PointerPress && ev.Button == 0:
			grab = ev.Window.X - h.shown.Peek()
			h.held.Set(true)
			h.grip.start(h.at(ev.Y))
		case ev.Kind != ui.PointerPress && h.held.Peek():
			h.pulled(ev, grab)
			if !h.held.Peek() {
				h.grip.end()
			}
		}
	}
}

// pulled moves the held edge to the pointer, which took it at grab, or lets it go.
func (e *pageEdge) pulled(ev ui.PointerEvent, grab float32) {
	if ev.Kind == ui.PointerMove {
		e.shown.Jump(min(max(ev.Window.X-grab, 0), slices.Max(e.stops(e.room()))))
		return
	}
	e.held.Set(false)
	e.restNear()
}

// key moves the edge from stop to stop.
func (e *pageEdge) key(k ui.KeyEvent) bool {
	if k.Mods != 0 {
		return false
	}
	switch k.Key {
	case ui.KeyLeft:
		e.rest(e.stop.Peek() - 1)
	case ui.KeyRight:
		e.rest(e.stop.Peek() + 1)
	case ui.KeyHome:
		e.rest(0)
	case ui.KeyEnd:
		e.rest(len(edgeShares))
	case ui.KeyEnter, ui.KeySpace:
		e.toggle()
	default:
		return false
	}
	return true
}
