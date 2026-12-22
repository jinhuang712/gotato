package window

import (
	"math"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	// cornerSize is the resize target and cornerInset the space around its mark.
	cornerSize  = 18
	cornerInset = 2.5
	// cornerSlop is how far a press on the grip moves and is still a click.
	cornerSlop = 3
)

// cardCorner resizes a card from the lower right.
func (a *App) cardCorner(card ui.Reader[CardPref]) {
	held := ui.NewSignal(false)
	ui.Row().Key("corner-"+card.Peek().Name).Style(s.Position(s.Absolute), s.Right(0), s.Bottom(0), s.Width(cornerSize), s.Height(cornerSize), s.Padding(cornerInset), s.Cursor(s.CursorResizeNWSE),
		cardHint, s.When(held, s.Opacity(1)), ui.Animate(&ui.Transition{Animation: fadeMotion, Opacity: true})).
		OnPointer(a.cornerDrag(card, held)).Children(func() {
		ui.Icon(cardGrip).Style(s.Width(cornerSize-2*cornerInset), s.Height(cornerSize-2*cornerInset), s.TextColor(a.look.muted))
	})
}

// sizeTo gives a card the size at which its corner is nearest to at.
func (a *App) sizeTo(name string, at ui.Point) {
	cards := a.prefs.Peek().layout()
	i := slices.IndexFunc(cards, named(name))
	now := cards[i]
	best, least := now.Size, float32(math.Inf(1))
	for _, size := range cardSizes[now.Place] {
		cards[i].Size = size
		if far := apart(at, a.cornerAt(cards, now)); far < least {
			best, least = size, far
		}
	}
	a.resizeCard(now, best)
}

func (a *App) resizeCard(card CardPref, size string) {
	if card.Size != size {
		card.Size = size
		a.setCard(card)
	}
}

// cornerAt is where the corner of a card would be in the sidebar for the given arrangement.
func (a *App) cornerAt(cards []CardPref, card CardPref) ui.Point {
	field := a.lift.fields[card.Place].LayoutBounds()
	spots := a.spots(card.Place, cards, field.W)
	spot, _ := spotOf(spots, card.Name)
	x := field.X + spot.box.X + spot.box.W
	return ui.Point{X: x, Y: field.Y + spot.box.Y + spot.box.H}
}

func (a *App) cornerDrag(card ui.Reader[CardPref], held *ui.Signal[bool]) func(ui.PointerEvent) {
	var press ui.Point
	var initial string
	return func(ev ui.PointerEvent) {
		now := card.Peek()

		held.Set(ev.Kind == ui.PointerPress || ev.Kind == ui.PointerMove)
		if ev.Kind == ui.PointerPress {
			press, initial = ev.Window, now.Size
		}
		if clickedLine(ev, press, now) {
			a.openCard(now.Name)
		}
		if ev.Kind != ui.PointerMove || a.smallOnly(now) {
			return
		}
		if now.Place == placeComposer {
			delta := (ev.Window.X - press.X) + (ev.Window.Y - press.Y)
			a.resizeCard(now, composerDragSize(initial, delta))
			return
		}
		a.sizeTo(now.Name, ev.Window)
	}
}

// clickedLine reports whether the grip of a one-line card over the composer was
// clicked and not dragged: the card is one button, its grip included.
func clickedLine(ev ui.PointerEvent, press ui.Point, card CardPref) bool {
	line := card.Size == cardSmall && card.Place == placeComposer
	return line && ev.Kind == ui.PointerRelease && ev.Button == 0 && apart(press, ev.Window) < cornerSlop*cornerSlop
}

// The bottom edge stays by the composer. Pulling one grip's length
// selects the other size without requiring a drag outside the window.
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
