package window

import (
	"math"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	// cornerSize is the resize target.
	cornerSize = 18
	// cornerSlop is how far a press on the grip moves and is still a click.
	cornerSlop = 3
)

// cardCorner resizes a card from the lower right.
func (l *lifting) cardCorner(card ui.Reader[CardPref]) {
	name := card.Peek().Name
	ui.Box().Key("corner-"+name).Style(s.Position(s.Absolute), s.Right(0), s.Bottom(0), s.Width(cornerSize), s.Height(cornerSize), s.Cursor(s.CursorResizeNWSE)).
		OnPointer(l.cornerDrag(card)).Children(func() {
		l.handles[name].corner.drawn(ui.Box().Style(filling), cornerSquares)
	})
	ui.OnCleanup(func() { unname(l.sizing, name) })
}

// sizeTo gives a card the size at which its corner is nearest to at.
func (l *lifting) sizeTo(name string, at ui.Point) {
	cards := l.prefs.Peek().layout()
	i := slices.IndexFunc(cards, named(name))
	now := cards[i]
	best, least := now.Size, float32(math.Inf(1))
	for _, size := range cardSizes[now.Place] {
		cards[i].Size = size
		if far := squareApart(at, l.cornerAt(cards, now)); far < least {
			best, least = size, far
		}
	}
	l.resizeCard(now, best)
}

func (l *lifting) resizeCard(card CardPref, size string) {
	if card.Size != size {
		card.Size = size
		l.view.setCard(card)
	}
}

// cornerAt is where the corner of a card would be in its place for the given
// arrangement.
func (l *lifting) cornerAt(cards []CardPref, card CardPref) ui.Point {
	field := l.fields[card.Place].LayoutBounds()
	spots := l.view.spots(card.Place, cards, field.W)
	spot, _ := spotOf(spots, card.Name)
	x := field.X + spot.box.X + spot.box.W
	return ui.Point{X: x, Y: field.Y + spot.box.Y + spot.box.H}
}

// holdCorner keeps the card whose corner the person holds.
func (l *lifting) holdCorner(name string, ev ui.PointerEvent) {
	if ev.Kind == ui.PointerPress || ev.Kind == ui.PointerMove {
		l.sizing.Set(name)
		return
	}
	unname(l.sizing, name)
}

func (l *lifting) cornerDrag(card ui.Reader[CardPref]) func(ui.PointerEvent) {
	var press ui.Point
	var initial string
	return func(ev ui.PointerEvent) {
		now := card.Peek()

		l.holdCorner(now.Name, ev)
		if ev.Kind == ui.PointerPress {
			press, initial = ev.Window, now.Size
		}
		if l.view.oneLine(now) && clicked(ev, press) {
			l.view.openCard(now.Name)
		}
		if ev.Kind != ui.PointerMove || l.view.smallOnly(now) {
			return
		}
		if now.Place == placeComposer {
			delta := (ev.Window.X - press.X) + (ev.Window.Y - press.Y)
			l.resizeCard(now, composerDragSize(initial, delta))
			return
		}
		l.sizeTo(now.Name, ev.Window)
	}
}

// oneLine reports whether a card over the composer is one line, small or its
// header alone: it is one button, its grip included.
func (v *cardsView) oneLine(card CardPref) bool {
	return card.Size == cardSmall && card.Place == placeComposer || v.headerOnly(card)
}

// clicked reports whether the grip was clicked and not dragged.
func clicked(ev ui.PointerEvent, press ui.Point) bool {
	return ev.Kind == ui.PointerRelease && ev.Button == 0 && squareApart(press, ev.Window) < cornerSlop*cornerSlop
}

// composerDragSize is the size a card over the composer takes after a drag of
// delta. Its bottom edge stays, so pulling the length of one grip is enough: a
// longer pull would have to leave the window.
func composerDragSize(initial string, delta float32) string {
	switch {
	case delta >= cornerSize:
		return cardLarge
	case delta <= -cornerSize:
		return cardSmall
	default:
		return initial
	}
}
