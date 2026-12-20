package window

import (
	"math"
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
	// cornerSize is the size of the corner a card is resized by, cornerMark of
	// the mark in it, and cornerInset the room between the mark and the edge.
	cornerSize  = 18
	cornerMark  = 8
	cornerInset = 2.5
	// cornerUp turns the mark for an upper corner, in degrees.
	cornerUp = -90
)

// heldCard is a card on the pointer, by its name.
type heldCard string

// lifting is the card the person drags.
type lifting struct {
	// name is the card that is up, "" for none, and landing says it was let
	// go and glides to its spot.
	name    *ui.Signal[string]
	landing *ui.Signal[bool]
	// cards is the arrangement the drag tries, nil for the one kept, and
	// tried the last one before the pointer let go.
	cards *ui.Signal[[]CardPref]
	tried []CardPref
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
}

func newLifting() lifting {
	return lifting{name: ui.NewSignal(""), landing: ui.NewSignal(false), cards: ui.NewSignalFunc([]CardPref(nil), nil), at: ui.NewSignal(ui.Point{}),
		cells: map[string]ui.Element{}, fields: map[string]ui.Element{}}
}

// arranged is the cards in their order, as a drag tries them or as they are
// kept. A binding that calls it follows both.
func (a *App) arranged() []CardPref {
	if cards := a.lift.cards.Get(); cards != nil {
		return cards
	}
	return a.prefs.Get().layout()
}

// lifts builds what a dragged card needs over the window: the card on the
// pointer, and while the pointer holds it a sheet under it that takes the
// pointer, so that nothing in the window answers to it.
func (a *App) lifts() {
	a.lift.way = ui.NewAnimated(1, cardMotion)
	ui.Watch(func() bool { return a.lift.landing.Get() && a.lift.way.Settled() }, func(down, _ bool) {
		if down {
			a.cardDown()
		}
	})
	ui.Show(func() bool { return a.lift.name.Get() != "" }, func() {
		ui.Overlay(func() {
			ui.Show(func() bool { return !a.lift.landing.Get() }, a.cardSheet)
			a.liftedCard()
		})
	})
}

// cardSheet builds the sheet that takes a dragged card anywhere over the
// window.
func (a *App) cardSheet() {
	ui.Box().Style(filling, s.Cursor(s.CursorGrabbing)).
		OnDragMove(func(v heldCard, at ui.Point) { a.carry(string(v), at) }).
		OnDragOver(func(_ heldCard, over bool) {
			if !over {
				a.letCardGo()
			}
		}).
		OnDrop(func(v heldCard, _ ui.Point) { a.keepCards(string(v)) })
}

// pickUp lifts a card from where it stands.
func (a *App) pickUp(name string) any {
	l := &a.lift
	l.box = l.cells[name].LayoutBounds()
	l.gripped, l.opened = false, false
	l.way.Jump(0)
	l.way.Set(1)
	l.landing.Set(false)
	l.cards.Set(a.prefs.Peek().layout())
	l.name.Set(name)
	return heldCard(name)
}

// carry moves the lifted card with the pointer, and has the others make room
// for it where it would go.
func (a *App) carry(name string, at ui.Point) {
	l := &a.lift
	if !l.gripped {
		l.gripped, l.grip = true, ui.Point{X: (at.X - l.box.X) / l.box.W, Y: at.Y - l.box.Y}
	}
	if l.cards.Peek() == nil {
		l.cards.Set(a.prefs.Peek().layout())
	}
	l.landing.Set(false)
	l.name.Set(name)
	l.at.Set(at)
	a.tryAt(name, at)
}

// tryAt puts the lifted card into the place under the pointer: the sidebar,
// or over the composer from anywhere over the conversation. Near the window's
// right edge it opens a sidebar that does not show.
func (a *App) tryAt(name string, at ui.Point) {
	l := &a.lift
	cards := l.cards.Peek()
	place := placeComposer
	edge := a.windowWidth()
	if !a.overviewShown.Peek() && at.X > edge-edgeOpens {
		l.opened = true
		a.overviewShown.Set(true)
	}
	if a.overviewShown.Peek() && at.X > edge-overviewWidth {
		place = placeSidebar
	}
	// The size is the kept one, so that a card that only passes over the
	// composer does not lose it.
	card := a.prefs.Peek().card(name).in(place)
	field := l.fields[place].LayoutBounds()
	if field.W == 0 {
		return
	}
	box := l.carried(1)
	center := ui.Point{X: box.X + box.W/2 - field.X, Y: box.Y + box.H/2 - field.Y}
	if next := a.arrange(cards, card, field.W, center); next != nil && !slices.Equal(next, cards) {
		l.cards.Set(next)
	}
}

// letCardGo sends the lifted card to its spot in the arrangement that is
// kept, which is the one before the drag unless a drop keeps the new one.
func (a *App) letCardGo() {
	l := &a.lift
	l.tried, l.box = l.cards.Peek(), a.shownLift()
	l.cards.Set(nil)
	l.way.Jump(0)
	l.way.Set(1)
	l.landing.Set(true)
}

// endDrag lets a card go that is still up as its drag ends.
//
// [LIVENESS] a card let go before a frame has no sheet under it to end the
// drag, and would stay up.
func (a *App) endDrag(name string) {
	if a.lift.name.Peek() == name && !a.lift.landing.Peek() {
		a.letCardGo()
	}
}

// keepCards keeps the arrangement a card was dropped in. The sidebar stays
// open for a card dropped there, which with less motion is down by now.
func (a *App) keepCards(name string) {
	p := a.prefs.Peek()
	p.Cards = a.lift.tried
	a.setPrefs(p)
	if p.card(name).Place == placeSidebar {
		a.overviewShown.Set(true)
	}
}

// cardDown ends the drag as the card reached its spot. A sidebar that opened
// for the card closes if the card did not stay there.
func (a *App) cardDown() {
	l := &a.lift
	if l.opened && a.prefs.Peek().card(l.name.Peek()).Place != placeSidebar {
		a.overviewShown.Set(false)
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
func (a *App) shownLift() ui.Rect {
	l := &a.lift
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

// liftedCard builds the card on the pointer, raised over the window. It keeps
// the look it was picked up in, and takes that of its spot as it is let go.
func (a *App) liftedCard() {
	first := a.prefs.Peek().card(a.lift.name.Peek())
	look := func() CardPref {
		if a.lift.landing.Get() {
			return a.prefs.Get().card(first.Name)
		}
		return first
	}
	ui.Box().IgnoreInput(true).Style(s.Position(s.Absolute), cardEdge, s.Overflow(s.Clip), s.Background(a.look.raised),
		s.When(func() bool { return !a.lift.landing.Get() }, liftShadow), s.Enter(s.Shadow(s.BoxShadow{})),
		ui.Animate(&ui.Transition{Animation: foldMotion, Shadow: true}),
		s.Dynamic(func() s.Attr {
			box := a.shownLift()
			return s.Of(s.Left(box.X), s.Top(box.Y), s.Width(box.W), s.Height(box.H))
		})).Children(func() {
		ui.DynamicOn(func() CardPref { return lookOf(look()) }, a.cardInside)
	})
}

// liftShadow is the shadow of a lifted card.
var liftShadow = s.Shadow(s.BoxShadow{Y: shadowDrop, Blur: shadowBlur, Spread: shadowSpread / 2, Color: colors.shadow})

// cardCorner resizes a card from the lower right. Over the composer cards
// grow upward and use the upper right, except Context which keeps its grip
// below the arrow that opens the view.
func (a *App) cardCorner(card ui.Reader[CardPref]) {
	now, held := card.Peek(), ui.NewSignal(false)
	isContext := now.Name == cardContext
	corner, turn := s.Of(s.Bottom(0), s.Align(s.End), s.Cursor(s.CursorResizeNWSE)), float32(0)
	if now.Place == placeComposer && !isContext {
		corner, turn = s.Of(s.Top(0), s.Align(s.Start), s.Cursor(s.CursorResizeNESW)), cornerUp
	}
	visibility := s.Of(s.Opacity(0), s.GroupHover(s.Opacity(1)))
	if isContext {
		visibility = contextHint
	}
	ui.Row().Key("corner-"+now.Name).Style(s.Position(s.Absolute), s.Right(0), s.Width(cornerSize), s.Height(cornerSize), s.Padding(cornerInset), s.Justify(s.End), corner,
		visibility, s.When(held, s.Opacity(1)), ui.Animate(&ui.Transition{Animation: fadeMotion, Opacity: true})).
		OnPointer(a.cornerDrag(card, held)).Children(func() {
		if isContext {
			ui.Icon(contextGrip).Style(s.Width(cornerSize-2*cornerInset), s.Height(cornerSize-2*cornerInset), s.TextColor(a.look.muted))
			return
		}
		ui.Show(func() bool { return lookOf(card.Get()).Place != placeComposer }, func() {
			ui.Icon(iconCorner).Style(s.Width(cornerMark), s.Height(cornerMark), s.TextColor(a.look.muted), s.Rotate(turn))
		})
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

// cornerAt is where the corner of a card would be in the window, were the
// cards as given. Over the composer the foot of the cards stays where it is.
func (a *App) cornerAt(cards []CardPref, card CardPref) ui.Point {
	field := a.lift.fields[card.Place].LayoutBounds()
	spots := a.spots(card.Place, cards, field.W)
	spot, _ := spotOf(spots, card.Name)
	x := field.X + spot.box.X + spot.box.W
	if card.Place == placeSidebar {
		return ui.Point{X: x, Y: field.Y + spot.box.Y + spot.box.H}
	}
	return ui.Point{X: x, Y: field.Y + field.H - heightOf(spots) + spot.box.Y}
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
		if ev.Kind != ui.PointerMove || a.folded(now) {
			return
		}
		if now.Name == cardContext && now.Place == placeComposer {
			delta := (ev.Window.X - press.X) + (ev.Window.Y - press.Y)
			a.resizeCard(now, contextDragSize(initial, delta))
			return
		}
		a.sizeTo(now.Name, ev.Window)
	}
}

// The bottom edge stays by the composer. Pulling one grip's length
// selects the other size without requiring a drag outside the window.
func contextDragSize(initial string, delta float32) string {
	switch {
	case delta >= cornerSize:
		return cardLarge
	case delta <= -cornerSize:
		return cardSmall
	default:
		return initial
	}
}
