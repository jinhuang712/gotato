package window

import (
	"bytes"
	"maps"
	"testing"

	"github.com/egoist/mygo/ui"
)

// handleSpots are points of a card near its two handles and away from both.
func handleSpots(box ui.Rect) (lead, corner, middle ui.Point) {
	const in = 14
	return ui.Point{X: box.X + in, Y: box.Y + in}, ui.Point{X: box.X + box.W - in, Y: box.Y + box.H - in}, ui.Point{X: box.X + box.W/2, Y: box.Y + box.H/2}
}

// wantHandles checks how far the handles of the Context card show and are held.
func (r *cardRig) wantHandles(when string, lead, leadHeld, corner, cornerHeld float32) {
	r.t.Helper()
	h := r.app.lift.handles[cardContext]
	got := [...]float32{h.lead.shown.Peek(), h.lead.press.Peek(), h.corner.shown.Peek(), h.corner.press.Peek()}
	if want := [...]float32{lead, leadHeld, corner, cornerHeld}; got != want {
		r.t.Errorf("%s: the handles stand at %v, want %v", when, got, want)
	}
}

// stills checks that no frame is drawn as time goes.
func (r *cardRig) stills(when string) {
	r.t.Helper()
	settle(r.tt)
	before := r.tt.Stats().Frames
	r.tt.Advance(measureIdle)
	if n := r.tt.Stats().Frames - before; n != 0 {
		r.t.Errorf("%s: drew %d frames, want a window at rest", when, n)
	}
}

// A handle shows near its own corner of the card, and nowhere else on it. Both show
// while the keyboard is in the card.
func TestCardHandlesShowNearTheirCorner(t *testing.T) {
	r := newCardRig(t)
	r.app.room.sidebarHidden.Set(true)
	r.tt.SetFocused(false)
	for _, form := range [][2]string{{placeSidebar, cardSmall}, {placeSidebar, cardMedium}, {placeSidebar, cardLarge}, {placeComposer, cardSmall}, {placeComposer, cardLarge}} {
		r.put(form[0], form[1])
		lead, corner, middle := handleSpots(r.box())
		away := ui.Point{X: 1, Y: 1}
		for _, at := range []struct {
			when         string
			to           ui.Point
			lead, corner float32
		}{{"away", away, 0, 0}, {"upper left", lead, 1, 0}, {"middle", middle, 0, 0}, {"lower right", corner, 0, 1}, {"away again", away, 0, 0}} {
			r.tt.MoveTo(at.to)
			r.stills(form[0] + " " + form[1] + " " + at.when)
			r.wantHandles(form[0]+" "+form[1]+" "+at.when, at.lead, 0, at.corner, 0)
		}
	}
	if err := r.tt.Focus("Context card"); err != nil {
		t.Fatal(err)
	}
	r.stills("keyboard")
	r.wantHandles("keyboard", 1, 0, 1, 0)
}

// texts is where each text the window shows stands.
func (r *cardRig) texts() map[string]ui.Rect {
	at := map[string]ui.Rect{}
	for _, text := range r.tt.Texts() {
		if box, ok := r.tt.Find(text); ok {
			at[text] = box
		}
	}
	return at
}

// Nothing in a card moves as the pointer or the keyboard comes and goes: neither a
// title nor a figure, nor a bar.
func TestNothingInACardMovesForItsHandles(t *testing.T) {
	r := newCardRig(t)
	r.tt.SetFocused(false)
	for _, place := range []string{placeSidebar, placeComposer} {
		for _, size := range cardSizes[place] {
			for _, name := range deckNames() {
				r.app.cards.setCard(CardPref{Name: name, Place: place, Size: size})
			}
			settle(r.tt)
			for _, name := range deckNames() {
				title := cardOf(name).title + " card"
				if !r.shows(title) {
					continue
				}
				r.tt.MoveTo(ui.Point{X: 1, Y: 1})
				settle(r.tt)
				rest := r.texts()
				lead, corner, middle := handleSpots(r.cardBox(title))
				for _, at := range []ui.Point{lead, middle, corner} {
					r.tt.MoveTo(at)
					settle(r.tt)
					if now := r.texts(); !maps.Equal(now, rest) {
						t.Errorf("%s, %s %s: what the card shows moved with the pointer at %v", title, place, size, at)
					}
				}
			}
		}
	}
}

// The figures of a card on one line end before the squares that resize it.
func TestTheResizeHandleClearsALine(t *testing.T) {
	r := newCardRig(t)
	r.putCard(cardProgress, placeComposer, cardSmall)
	box, count := r.cardBox("Progress card"), r.mustFind("2 / 3")
	left := box.X + box.W - cardBorder
	for _, sq := range cornerSquares(ui.Rect{W: cornerSize, H: cornerSize}, 1, 1) {
		left = min(left, box.X+box.W-cardBorder-cornerSize+float32(sq.x-sq.side/2))
	}
	if end := count.X + count.W; end > left {
		t.Errorf("the count ends at %v, want it before the squares at %v", end, left)
	}
}

// The squares of the Context keep their width under a pointer at either handle.
func TestTheContextSquaresKeepTheirWidth(t *testing.T) {
	r := newCardRig(t)
	r.put(placeSidebar, cardMedium)
	const scale = 2
	r.tt.SetScale(scale)
	r.tt.SetFocused(false)
	end := func() [4]uint8 {
		box, img := r.box(), r.tt.Image()
		x := int(box.X+box.W-cardBorder-cardPadX)*scale - scale
		y := int(box.Y+cardBorder+cardPadY+cardHead+curveOver+stripSquares.side/2) * scale
		return [4]uint8(img.Pix[img.PixOffset(x, y):])
	}
	ground := func() [4]uint8 {
		box, img := r.box(), r.tt.Image()
		return [4]uint8(img.Pix[img.PixOffset(int(box.X+box.W/2)*scale, int(box.Y+cardBorder+cardPadY/2)*scale):])
	}
	_, corner, _ := handleSpots(r.box())
	for _, at := range []ui.Point{{X: 1, Y: 1}, corner} {
		r.tt.MoveTo(at)
		settle(r.tt)
		if end() == ground() {
			t.Errorf("the squares end short of the figures with the pointer at %v", at)
		}
	}
}

// A press near the handle holds it, and so does a drag from anywhere on the card.
// Let go, it comes together again.
func TestTheMoveHandleIsHeldWithTheCard(t *testing.T) {
	r := newCardRig(t)
	r.app.room.sidebarHidden.Set(true)
	r.put(placeSidebar, cardMedium)
	r.tt.SetFocused(false)
	lead, _, _ := handleSpots(r.box())
	r.tt.MoveTo(lead)
	r.tt.Press(lead, 0)
	r.stills("pressed")
	r.wantHandles("pressed", 1, 1, 0, 0)
	r.tt.MoveTo(ui.Point{X: lead.X, Y: lead.Y + cardFar})
	r.tt.MoveTo(overTalk)
	r.stills("carried")
	r.wantHandles("carried", 1, 1, 0, 0)
	r.tt.Release(ui.Point{X: 1, Y: 1})
	r.tt.MoveTo(ui.Point{X: 1, Y: 1})
	r.stills("let go")
	r.wantHandles("let go", 0, 0, 0, 0)

	r.put(placeSidebar, cardMedium)
	_, _, middle := handleSpots(r.box())
	r.tt.MoveTo(middle)
	r.tt.Press(middle, 0)
	r.tt.MoveTo(ui.Point{X: middle.X, Y: middle.Y + cardFar})
	settle(r.tt)
	r.wantHandles("carried by its middle", 1, 1, 0, 0)
	r.tt.Release(ui.Point{X: 1, Y: 1})
}

func TestTheResizeHandleIsHeldWhileItResizes(t *testing.T) {
	r := newCardRig(t)
	r.app.room.sidebarHidden.Set(true)
	r.put(placeSidebar, cardMedium)
	r.tt.SetFocused(false)
	box := r.box()
	at := ui.Point{X: box.X + box.W - cornerSize/2, Y: box.Y + box.H - cornerSize/2}
	r.tt.MoveTo(at)
	settle(r.tt)
	r.tt.Press(at, 0)
	r.tt.MoveTo(ui.Point{X: at.X, Y: at.Y + 2*handleReach})
	r.stills("resizing")
	r.wantHandles("resizing", 0, 0, 1, 1)
	r.tt.Release(ui.Point{X: 1, Y: 1})
	r.tt.MoveTo(ui.Point{X: 1, Y: 1})
	r.stills("resized")
	r.wantHandles("resized", 0, 0, 0, 0)
}

// The squares part while they are held, and with less motion only their ink
// changes, at once.
func TestCardHandlesWithLessMotion(t *testing.T) {
	r := newCardRig(t)
	r.put(placeSidebar, cardMedium)
	r.tt.SetFocused(false)
	r.tt.SetReduceMotion(true)
	settle(r.tt)
	lead, _, _ := handleSpots(r.box())
	rest := bytes.Clone(r.tt.Image().Pix)
	r.tt.MoveTo(lead)
	r.tt.Frame()
	r.wantHandles("near, with less motion", 1, 0, 0, 0)
	if bytes.Equal(rest, r.tt.Image().Pix) {
		t.Error("no handle shows")
	}
	slot := ui.Rect{W: iconSize, H: iconSize}
	still, parted := leadSquares(slot, 1, 0), leadSquares(slot, 1, 1)
	for i, q := range leadSquares(slot, 0, 0) {
		if q.x != still[i].x || q.y != still[i].y || q.side != still[i].side {
			t.Errorf("square %d moves with less motion: %v, then %v", i, q, still[i])
		}
		if (parted[i].blue == 1) != (i == leadColumns) {
			t.Errorf("square %d has %v of the blue, want it on the middle left one alone", i, parted[i].blue)
		}
	}
	if parted[1].x-parted[0].x <= still[1].x-still[0].x {
		t.Error("the squares do not part")
	}
}
