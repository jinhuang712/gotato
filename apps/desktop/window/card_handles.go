package window

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// handleReach is how far from a corner of a card, in points along each side, the
// pointer brings its handle up.
const handleReach = 36

// The squares of the handle that moves a card, in points: the room between two
// columns and two rows, the side of a square, and how much each grows while the
// card is held.
const (
	leadColumns = 2
	leadRows    = 3
	leadMidCol  = float64(leadColumns-1) / 2
	leadMidRow  = float64(leadRows-1) / 2
	leadAcross  = 4.25
	leadDown    = 3.8
	leadSide    = 2.25
	leadWiden   = 0.77
	leadHeight  = 0.40
	leadGrow    = 0.12
)

// The ink of the handle that moves a card, what holding the card adds to it, and
// what that adds to the square which turns blue.
const (
	leadInk      = 0.59
	leadInkOuter = 0.10
	leadInkInner = 0.35
)

// The squares of the handle that resizes a card, in points: how far their middle
// is from the two edges, the step between two of them, the side of a square, and
// how much each changes while the person resizes.
const (
	cornerFrom     = 7.3
	cornerStep     = 3
	cornerSide     = 2.16
	cornerFromHeld = 0.58
	cornerStepHeld = 0.23
	cornerGrow     = 0.14
)

// handle is one of the two handles of a card: how far it shows, and how far it is
// held, each from 0 to 1.
type handle struct{ shown, press *ui.Animated }

func newHandle() handle {
	return handle{ui.NewAnimated(0, gripMotion(gripCome)), ui.NewAnimated(0, gripMotion(gripCome))}
}

// follow moves the handle to what shown and held say now, and with it as they
// change. A handle that is held shows.
func (h handle) follow(shown, held func() bool) {
	goes := func(x *ui.Animated, leaves ui.Animation) func(on, was bool) {
		return func(on, _ bool) {
			if on {
				x.Animate(1, gripMotion(gripCome))
				return
			}
			x.Animate(0, leaves)
		}
	}
	ui.Watch(func() bool { return shown() || held() }, goes(h.shown, gripMotion(gripGo)))
	ui.Watch(held, goes(h.press, gripMotion(gripRelease)))
}

// drawn has a box paint the handle, and again as it comes, goes and is held.
func (h handle) drawn(box ui.Element, squares func(r ui.Rect, press, spread float64) []square) {
	box.IgnoreInput(true).Draw(func(p *ui.Painter, r ui.Rect) {
		if shown := h.shown.Peek(); shown > 0 {
			press := float64(h.press.Peek())
			drawSquares(p, r, squares(r, press, spreadOf(p, press)), float64(shown))
		}
	})
	repaints(box, h.shown, h.press)
}

// repaints paints a drawing again as what it shows moves.
func repaints(box ui.Element, moves ...*ui.Animated) {
	ui.Effect(func() {
		for _, x := range moves {
			x.Get()
		}
		box.Repaint()
	})
}

// cardHandles are the handles of a card: lead at its upper left, which marks that
// it moves, and corner at its lower right, which resizes it.
type cardHandles struct{ lead, corner handle }

// nearHandle is the part of a card the pointer is near: its upper left, or its lower
// right for corner. The zero one is none.
type nearHandle struct {
	name   string
	corner bool
}

// follow makes the handles of every card, which outlive the cells of the cards: a
// dragged card shows its own over the window.
func (l *lifting) follow() {
	for _, kind := range cardDeck() {
		name := kind.name
		h := cardHandles{newHandle(), newHandle()}
		near := func(corner bool) func() bool {
			return func() bool { return l.near.Get() == nearHandle{name, corner} || l.keyed.Get() == name }
		}
		h.lead.follow(near(false), func() bool {
			return l.name.Get() == name && !l.landing.Get() || l.pressed.Get() == name && l.near.Get() == nearHandle{name: name}
		})
		h.corner.follow(near(true), func() bool { return l.sizing.Get() == name })
		l.handles[name] = h
	}
}

// feels follows where the pointer is over the cell of a card.
func (l *lifting) feels(name string, cell ui.Element) {
	leave := func() {
		if l.near.Peek().name == name {
			l.near.Set(nearHandle{})
		}
	}
	cell.OnPointerMove(func(x, y float32) {
		box := cell.LayoutBounds()
		l.near.Set(spotNear(name, x, y, box.W, box.H))
	}).OnHover(func(in bool) {
		if !in {
			leave()
		}
	})
	ui.OnCleanup(leave)
}

// presses follows whether the button of a card is pressed, and whether the
// keyboard is in the card. A press leaves the focus on the button, which does not
// count.
func (l *lifting) presses(name string, button ui.Element) {
	cell := l.cells[name]
	button.OnPress(func(down bool) {
		if down {
			l.pressed.Set(name)
			return
		}
		unname(l.pressed, name)
	})
	ui.Watch(func() bool {
		return button.FocusVisible() || cell.FocusWithin() && !button.Focused()
	}, func(in, _ bool) {
		if in {
			l.keyed.Set(name)
			return
		}
		unname(l.keyed, name)
	})
	ui.OnCleanup(func() {
		unname(l.pressed, name)
		unname(l.keyed, name)
	})
}

// unname takes the name of a card out of sig, unless another card took its place.
func unname(sig *ui.Signal[string], name string) {
	if sig.Peek() == name {
		sig.Set("")
	}
}

// spotNear is the handle of a card of w by h that a point in it is near.
func spotNear(name string, x, y, w, h float32) nearHandle {
	switch {
	case x < handleReach && y < handleReach:
		return nearHandle{name: name}
	case x > w-handleReach && y > h-handleReach:
		return nearHandle{name, true}
	}
	return nearHandle{}
}

// leadSquares are the six squares in the middle of the slot r, which part while
// the card is held as the middle left one turns blue.
func leadSquares(r ui.Rect, press, spread float64) []square {
	const middle = leadColumns // the first square of the second row
	q := make([]square, leadColumns*leadRows)
	for i := range q {
		column, row := float64(i%leadColumns)-leadMidCol, float64(i/leadColumns)-leadMidRow
		q[i] = square{
			x: float64(r.W)/2 + column*(leadAcross+leadWiden*spread), y: float64(r.H)/2 + row*(leadDown+leadHeight*spread),
			side: leadSide + leadGrow*spread, ink: leadInk + leadInkOuter*press,
		}
	}
	q[middle].ink, q[middle].blue = leadInk+leadInkInner*press, press
	return q
}

// cornerSquares are the three squares at the lower right of the slot r, on the
// diagonal.
func cornerSquares(r ui.Rect, press, spread float64) []square {
	from, step := cornerFrom-cornerFromHeld*spread, cornerStep+cornerStepHeld*spread
	middle := square{x: float64(r.W) - from, y: float64(r.H) - from, side: cornerSide + cornerGrow*spread}
	return gripSquares(middle, step, -step, press)
}

// cardLead builds the mark at the start of a card: its icon, and in its place the
// handle that moves the card, near the pointer and while the card is held.
func (l *lifting) cardLead(name string, look s.Attr) {
	h := l.handles[name].lead
	ui.Icon(cardOf(name).icon).Style(look, s.Opacity(func() float32 { return 1 - h.shown.Get() }))
	h.drawn(ui.Box().Style(look, s.Position(s.Absolute)), leadSquares)
}
