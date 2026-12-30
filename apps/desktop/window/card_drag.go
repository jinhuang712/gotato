package window

import (
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// cardMotion is how a dragged card goes to its spot and how the others make
// room for it, and sizeMotion how the cards move as one takes another size.
// Both are springs with no bounce, so that a card sent elsewhere on its way
// turns without a jolt.
var (
	cardMotion = ui.Animation{Spring: ui.SpringOptions{Duration: cardTime}}
	sizeMotion = ui.Animation{Spring: ui.SpringOptions{Duration: sizeTime}}
)

const (
	// cardTime and sizeTime are the periods of the springs.
	cardTime = 340 * time.Millisecond
	sizeTime = 420 * time.Millisecond
	// edgeOpens is how near to the window's right edge a card opens the
	// sidebar.
	edgeOpens = 56
)

// heldCard is a card on the pointer, by its name.
type heldCard string

// lifting is the card the person drags.
type lifting struct {
	prefs *preferences
	room  *roomView
	// view is where the cards stand.
	view *cardsView
	// windowWidth is how wide the window is.
	windowWidth func() float32

	// name is the card that is up, "" for none, and landing says it was let
	// go and glides to its spot.
	name    *ui.Signal[string]
	landing *ui.Signal[bool]
	// cards is the arrangement the drag tries, nil for the one kept, and
	// tried the last one before the pointer let go.
	cards *ui.Signal[[]CardPref]
	tried []CardPref
	// first is the card as it stood when it was picked up.
	first CardPref
	// box is where the card was picked up, or let go, at is the pointer, and
	// grip where it holds the card, as a share of its width and in points from
	// its top, once it moved.
	box     ui.Rect
	at      *ui.Signal[ui.Point]
	grip    ui.Point
	gripped bool
	// way is how far a card that was picked up came to the width it is carried
	// at, or one that was let go to its spot, from 0 to 1.
	way *ui.Animated
	// cells are the cards as they stand in the window, and fields the places
	// they stand in.
	cells  map[string]ui.Element
	fields map[string]ui.Element
	// opened says the drag opened the sidebar.
	opened bool

	// handles are the handles of each card by its name. near is the one under
	// the pointer, and pressed, sizing and keyed the card that is pressed, that
	// the person resizes and that has the keyboard, "" for none.
	handles                map[string]cardHandles
	near                   *ui.Signal[nearHandle]
	pressed, sizing, keyed *ui.Signal[string]
}

func newLifting(prefs *preferences, room *roomView, view *cardsView, windowWidth func() float32) lifting {
	return lifting{prefs: prefs, room: room, view: view, windowWidth: windowWidth,
		name: ui.NewSignal(""), landing: ui.NewSignal(false), cards: ui.NewSignalFunc([]CardPref(nil), nil), at: ui.NewSignal(ui.Point{}),
		cells: map[string]ui.Element{}, fields: map[string]ui.Element{},
		handles: map[string]cardHandles{}, near: ui.NewSignal(nearHandle{}),
		pressed: ui.NewSignal(""), sizing: ui.NewSignal(""), keyed: ui.NewSignal("")}
}

// arranged is the cards in their order, as a drag tries them or as they are
// kept. A binding that calls it follows both.
func (l *lifting) arranged() []CardPref {
	if cards := l.cards.Get(); cards != nil {
		return cards
	}
	return l.prefs.Get().layout()
}

// lifts builds what a dragged card needs over the window: the card on the
// pointer, and while the pointer holds it a sheet under it that takes the
// pointer, so that nothing in the window answers to it.
func (l *lifting) lifts() {
	l.way = ui.NewAnimated(1, cardMotion)
	l.follow()
	ui.Watch(func() bool { return l.landing.Get() && l.way.Settled() }, func(down, _ bool) {
		if down {
			l.cardDown()
		}
	})
	ui.Show(func() bool { return l.name.Get() != "" }, func() {
		ui.Overlay(func() {
			ui.Show(func() bool { return !l.landing.Get() }, l.cardSheet)
			l.liftedCard()
		})
	})
}

// cardSheet builds the sheet that takes a dragged card anywhere over the
// window.
func (l *lifting) cardSheet() {
	ui.Box().Style(filling, s.Cursor(s.CursorGrabbing)).
		OnDragMove(func(v heldCard, at ui.Point) { l.carry(string(v), at) }).
		OnDragOver(func(_ heldCard, over bool) {
			if !over {
				l.letCardGo()
			}
		}).
		OnDrop(func(v heldCard, _ ui.Point) { l.view.keepCards(l.tried, string(v)) })
}

// pickUp lifts a card from where it stands.
func (l *lifting) pickUp(name string) any {
	// Before the card is up, which opens one that gave way to others.
	l.first = ui.Untrack(func() CardPref { return l.view.standing(l.prefs.Get().card(name)) })
	l.box = l.cells[name].LayoutBounds()
	l.gripped, l.opened = false, false
	l.way.Jump(0)
	l.way.Set(1)
	l.landing.Set(false)
	l.cards.Set(l.prefs.Peek().layout())
	l.name.Set(name)
	return heldCard(name)
}

// carry moves the lifted card with the pointer, and has the others make room
// for it where it would go.
func (l *lifting) carry(name string, at ui.Point) {
	if !l.gripped {
		l.gripped, l.grip = true, ui.Point{X: (at.X - l.box.X) / l.box.W, Y: at.Y - l.box.Y}
	}
	if l.cards.Peek() == nil { // The pointer left the window, which put the cards back, and came in again.
		l.cards.Set(l.prefs.Peek().layout())
	}
	l.landing.Set(false)
	l.name.Set(name)
	l.at.Set(at)
	l.tryAt(name, at)
}

// tryAt puts the lifted card into the place under the pointer: the sidebar,
// or over the composer from anywhere over the conversation. Near the window's
// right edge it opens a sidebar that does not show.
func (l *lifting) tryAt(name string, at ui.Point) {
	cards := l.cards.Peek()
	place := placeComposer
	edge := l.windowWidth()
	if !ui.Untrack(l.room.overviewSeen) && at.X > edge-edgeOpens {
		l.opened = true
		l.room.openOverview()
	}
	if ui.Untrack(l.room.overviewSeen) && at.X > edge-overviewWidth {
		place = placeSidebar
	}
	// The size is the kept one, so that a card that only passes over the
	// composer does not lose it.
	card := l.prefs.Peek().card(name).in(place)
	field := l.fields[place].LayoutBounds()
	if field.W == 0 {
		return
	}
	box := l.carried(1)
	center := ui.Point{X: box.X + box.W/2 - field.X, Y: box.Y + box.H/2 - field.Y}
	if next := l.view.arrange(cards, card, field.W, center); next != nil && !slices.Equal(next, cards) {
		l.cards.Set(next)
	}
}

// letCardGo sends the lifted card to its spot in the arrangement that is
// kept, which is the one before the drag unless a drop keeps the new one.
func (l *lifting) letCardGo() {
	l.tried, l.box = l.cards.Peek(), l.shownLift()
	l.cards.Set(nil)
	l.way.Jump(0)
	l.way.Set(1)
	l.landing.Set(true)
}

// endDrag lets a card go that is still up as its drag ends.
//
// [LIVENESS] a card let go before a frame has no sheet under it to end the drag, and would stay up.
func (l *lifting) endDrag(name string) {
	if l.name.Peek() == name && !l.landing.Peek() {
		l.letCardGo()
	}
}

// cardDown ends the drag as the card reached its spot. A sidebar that opened
// for the card closes if the card did not stay there.
func (l *lifting) cardDown() {
	if l.opened && l.prefs.Peek().card(l.name.Peek()).Place != placeSidebar {
		l.room.closeOverview()
	}
	l.landing.Set(false)
	l.name.Set("")
}

// carried is where the lifted card is under the pointer, way of the way to the
// width it is carried at: no wider than the sidebar's cards, so that a card
// from over the composer does not reach past the window.
func (l *lifting) carried(way float32) ui.Rect {
	at, wide := l.at.Get(), mix(l.box.W, min(l.box.W, overviewWidth-2*overviewPad), way)
	return ui.Rect{X: at.X - l.grip.X*wide, Y: at.Y - l.grip.Y, W: wide, H: l.box.H}
}

// mix is the value way of the way between two.
func mix(from, to, way float32) float32 { return from + (to-from)*way }

// shownLift is where the lifted card shows: under the pointer, or on its way
// to its spot.
func (l *lifting) shownLift() ui.Rect {
	way := l.way.Get()
	if !l.landing.Get() {
		if !l.gripped {
			return l.box
		}
		return l.carried(way)
	}
	from, to := l.box, l.cells[l.name.Get()].LayoutBounds()
	return ui.Rect{X: mix(from.X, to.X, way), Y: mix(from.Y, to.Y, way), W: mix(from.W, to.W, way), H: mix(from.H, to.H, way)}
}

// lookFrom is the look of the card on the pointer, which was picked up as first.
// One that looks the same in both places keeps its look as it lands.
func (l *lifting) lookFrom(first CardPref) CardPref {
	if !l.landing.Get() {
		return lookOf(first)
	}
	now := l.view.standing(l.prefs.Get().card(first.Name))
	if now.Size == first.Size && now.Size != cardSmall && !l.view.headerOnly(now) && !l.view.headerOnly(first) {
		return lookOf(first)
	}
	return lookOf(now)
}

// liftedCard builds the card on the pointer, raised over the window. It keeps
// the look it was picked up in, and takes that of its spot as it is let go.
func (l *lifting) liftedCard() {
	first := l.first
	ui.Box().IgnoreInput(true).Style(s.Position(s.Absolute), cardEdge, s.Overflow(s.Clip), s.Background(colors.raised),
		s.When(func() bool { return !l.landing.Get() }, liftShadow), s.Enter(s.Shadow(s.BoxShadow{})),
		ui.Animate(&ui.Transition{Animation: foldMotion, Shadow: true}),
		s.Dynamic(func() s.Attr {
			box := l.shownLift()
			return s.Of(s.Left(box.X), s.Top(box.Y), s.Width(box.W), s.Height(box.H))
		})).Children(func() {
		ui.DynamicOn(func() CardPref { return l.lookFrom(first) }, l.view.cardInside)
	})
}

// liftShadow is the shadow of a lifted card.
var liftShadow = s.Shadow(s.BoxShadow{Y: shadowDrop, Blur: shadowBlur, Spread: shadowSpread / 2, Color: colors.shadow})
