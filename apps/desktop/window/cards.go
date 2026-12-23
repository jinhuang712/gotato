package window

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// cardsView is the deck of cards beside the conversation and over the
// composer: where each stands, how large it is, and what it shows.
type cardsView struct {
	// a is the App the cards belong to.
	a *App
	// onRow is the key of the row of a card under the pointer, whose card is not
	// filled around it, and "" when the pointer is on none.
	onRow *ui.Signal[string]
}

func newCardsView(a *App) cardsView { return cardsView{a: a, onRow: ui.NewSignal("")} }

// setCard keeps where the person put a card and the size they gave it. A
// card that goes to the sidebar opens it, so that the card stays in view.
func (v *cardsView) setCard(card CardPref) {
	p := v.a.prefs.Peek()
	before := p.card(card.Name)
	p.Cards = p.layout()
	p.Cards[slices.IndexFunc(p.Cards, named(card.Name))] = card
	v.a.lift.kept.Set(card.Name)
	v.a.prefs.keep(p)
	if card.Place == placeSidebar && before.Place != placeSidebar {
		v.a.room.openOverview()
	}
}

// cardsIn builds the cards of a place, each where it stands. The place is as
// high as they are and the gap under them, and takes no room when it has none.
func (v *cardsView) cardsIn(place string) {
	field := ui.Box().Key("cards-"+place).Style(s.NoShrink(true), s.Margin(0, 0, -overviewGap, 0))
	v.a.lift.fields[place] = field
	size := field.Size()
	spots := ui.NewMemoFunc(func() []cardSpot {
		room := size.Get().Width
		if room == 0 {
			room = columnWidth
		}
		return v.spots(place, v.a.lift.arranged(), room)
	}, slices.Equal)
	var moved func()
	if place == placeComposer {
		moved = v.a.composerMoved
	}
	v.growsTo(field, func() float32 { return heightOf(spots.Get()) }, moved)
	field.Children(func() {
		type standing struct{ conv, name string }
		ui.For(func() []standing {
			var out []standing
			for _, spot := range spots.Get() {
				out = append(out, standing{v.a.convs.currentID(), spot.card.Name})
			}
			return out
		}, func(c standing) standing { return c }, func(c standing) { v.cardCell(c.name, spots) })
	})
}

// heightOf is the height of a place: that of its cards, and the gap under
// them.
func heightOf(spots []cardSpot) float32 {
	tall := float32(0)
	for _, spot := range spots {
		tall = max(tall, spot.box.Y+spot.box.H+overviewGap)
	}
	return tall
}

// growsTo gives a place its height, which moves as its cards do and jumps as
// another conversation opens. moved, when there is one, is told of each frame
// the height moves in, and not of a jump.
func (v *cardsView) growsTo(field ui.Element, tall func() float32, moved func()) {
	type grown struct {
		conv string
		read bool
		tall float32
	}
	height := ui.NewAnimated(tall(), sizeMotion)
	moves := false
	ui.Watch(func() grown {
		cv := v.a.convs.current()
		return grown{v.a.convs.currentID(), cv != nil && cv.read.Get(), tall()}
	}, func(is, was grown) {
		moves = is.conv == was.conv && was.read
		if !moves {
			height.Jump(is.tall)
			return
		}
		if v.a.lift.name.Peek() != "" {
			height.Animate(is.tall, cardMotion)
			return
		}
		height.Set(is.tall)
	})
	field.Style(s.Height(height.Get))
	if moved != nil {
		// [IMPORTANT] the cards over the composer take their room from the foot of the stream, frame by frame as they grow: without it a message at the top of the view rises and falls back.
		ui.Watch(height.Get, func(float32, float32) {
			if moves {
				moved()
			}
		})
	}
}

// cardMatch tells a card from the others as it goes from one place to
// another.
type cardMatch struct{ conv, name string }

// cardCell builds a card where it stands: a click opens its details, a right
// click the menu of its size and its place, a drag takes it elsewhere, and its
// corner resizes it. It has the window's ground, so that a card passes over
// another and not through it.
func (v *cardsView) cardCell(name string, spots ui.Reader[[]cardSpot]) {
	spot := lastSpot(name, spots)
	cell := ui.Box().Key("cell-"+name).Group().Style(s.Position(s.Absolute), cardEdge, s.Overflow(s.Clip), s.Background(v.a.look.canvas), s.Enter(s.Opacity(0)),
		s.Dynamic(func() s.Attr {
			at := spot.Get()
			wide := s.Width(at.box.W)
			if at.card.Size != cardSmall {
				wide = s.Width(s.Fill)
			}
			return s.Of(s.Left(at.box.X), s.Top(at.box.Y), wide, s.Height(at.box.H))
		}), s.Dynamic(v.cardMoves(name)))
	v.a.lift.cells[name] = cell
	cell.Children(func() {
		// The toolkit draws a copy of what is dragged under the pointer, which
		// is this box: it is clear while the window draws the card itself.
		inside := ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.When(func() bool { return v.a.lift.name.Get() == name }, s.Opacity(0)))
		inside.OnDragging(func(on bool) {
			if !on {
				v.a.lift.endDrag(name)
			}
		})
		inside.DragFrom(func() any { return v.a.lift.pickUp(name) }).Children(func() {
			card := ui.NewMemo(func() CardPref { return spot.Get().card })
			v.cardButton(card)
			ui.Show(func() bool { return !v.a.room.smallOnly(card.Get()) }, func() { v.a.lift.cardCorner(card) })
		})
	})
}

// lastSpot follows the spot of a card, and keeps the last one as the card
// leaves.
func lastSpot(name string, spots ui.Reader[[]cardSpot]) ui.Reader[cardSpot] {
	last, _ := spotOf(spots.Peek(), name)
	return ui.NewMemo(func() cardSpot {
		if at, ok := spotOf(spots.Get(), name); ok {
			last = at
		}
		return last
	})
}

// cardMoves is how a card moves: it flies from one place to the other, makes
// room for a dragged one, and while it is dragged its spot, filled faintly,
// fades in where it is.
func (v *cardsView) cardMoves(name string) func() s.Attr {
	match := cardMatch{v.a.convs.currentID(), name}
	flies := ui.Animate(&ui.Transition{Animation: sizeMotion, Position: true, Size: true, Match: match})
	yields := ui.Animate(&ui.Transition{Animation: cardMotion, Position: true, Size: true, Match: match})
	stays := s.Of(ui.Animate(&ui.Transition{Animation: cardMotion, Position: true, Size: true, Opacity: true}), s.Background(v.a.look.fill), s.BorderColor(s.Transparent))
	return func() s.Attr {
		switch v.a.lift.name.Get() {
		case "":
			return flies
		case name:
			return stays
		default:
			return yields
		}
	}
}

// cardButton builds what a card shows and what opens from it.
func (v *cardsView) cardButton(card ui.Reader[CardPref]) {
	now := card.Peek()
	face := v.face(v.a.convs.current(), now)
	b := ui.ButtonBase().Key("card-"+now.Name).Label(face.title+" card").Style(s.Width(s.Fill), s.Height(s.Fill), s.Radius(radiusControl),
		s.When(func() bool { return v.onRow.Get() == "" }, ground))
	b.Children(func() { ui.DynamicOn(func() CardPref { return lookOf(card.Get()) }, v.cardInside) })
	v.a.popups.contextMenu(b, func(m *letterMenu) { v.cardMenu(m, card.Peek()) })
	b.OnClick(func() { v.openCard(now.Name) })
}

// openCard opens what a click on a card leads to.
func (v *cardsView) openCard(name string) {
	v.a.panes.openInspection(inspectionTarget{card: name})
}

// cardMenu fills the menu of a card: the sizes it has where it stands, which
// are off while it stands as one line for want of room, and the way to the
// other place.
func (v *cardsView) cardMenu(m *letterMenu, card CardPref) {
	if steps := v.a.convs.semantic().Steps; card.Name == cardProgress && len(steps) > 0 {
		c := ui.Current()
		m.Item("Copy checklist", ui.KeyC).Icon(menuChecklist).OnClick(func() { c.WriteClipboard(progressMarkdown(steps)) })
		m.Separator()
	}
	for _, size := range cardSizes[card.Place] {
		m.Item(sizeNames[size], sizeKeys[size]).Radio(card.Size == size).Disabled(v.a.room.smallOnly(card)).OnClick(func() {
			v.setCard(CardPref{Name: card.Name, Place: card.Place, Size: size})
		})
	}
	m.Separator()
	if card.Place == placeComposer {
		m.Item("Move to the sidebar", ui.KeyV).Icon(iconOverview).OnClick(func() { v.setCard(v.a.prefs.Peek().card(card.Name).in(placeSidebar)) })
	} else {
		m.Item("Move over the composer", ui.KeyV).OnClick(func() { v.setCard(card.in(placeComposer)) })
	}
}
