package window

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// setCard keeps where the person put a card and the size they gave it. A
// card that goes to the sidebar opens it, so that the card stays in view.
func (a *App) setCard(card CardPref) {
	p := a.prefs.Peek()
	before := p.card(card.Name)
	p.Cards = p.layout()
	p.Cards[slices.IndexFunc(p.Cards, named(card.Name))] = card
	a.lift.kept.Set(card.Name)
	a.setPrefs(p)
	if card.Place == placeSidebar && before.Place != placeSidebar {
		a.openOverview()
	}
}

// cardsIn builds the cards of a place, each where it stands. The place is as
// high as they are and the gap under them, and takes no room when it has none.
func (a *App) cardsIn(place string) {
	field := ui.Box().Key("cards-"+place).Style(s.NoShrink(true), s.Margin(0, 0, -overviewGap, 0))
	a.lift.fields[place] = field
	size := field.Size()
	spots := ui.NewMemoFunc(func() []cardSpot {
		room := size.Get().Width
		if room == 0 {
			room = columnWidth
		}
		return a.spots(place, a.arranged(), room)
	}, slices.Equal)
	var moved func()
	if place == placeComposer {
		moved = a.composerMoved
	}
	a.growsTo(field, func() float32 { return heightOf(spots.Get()) }, moved)
	field.Children(func() {
		type standing struct{ conv, name string }
		ui.For(func() []standing {
			var out []standing
			for _, spot := range spots.Get() {
				out = append(out, standing{a.convID(), spot.card.Name})
			}
			return out
		}, func(c standing) standing { return c }, func(c standing) { a.cardCell(c.name, spots) })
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
func (a *App) growsTo(field ui.Element, tall func() float32, moved func()) {
	type grown struct {
		conv string
		read bool
		tall float32
	}
	height := ui.NewAnimated(tall(), sizeMotion)
	moves := false
	ui.Watch(func() grown {
		cv := a.conv()
		return grown{a.convID(), cv != nil && cv.read.Get(), tall()}
	}, func(is, was grown) {
		moves = is.conv == was.conv && was.read
		if !moves {
			height.Jump(is.tall)
			return
		}
		if a.lift.name.Peek() != "" {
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
func (a *App) cardCell(name string, spots ui.Reader[[]cardSpot]) {
	spot := lastSpot(name, spots)
	cell := ui.Box().Key("cell-"+name).Group().Style(s.Position(s.Absolute), cardEdge, s.Overflow(s.Clip), s.Background(a.look.canvas), s.Enter(s.Opacity(0)),
		s.Dynamic(func() s.Attr {
			at := spot.Get()
			wide := s.Width(at.box.W)
			if at.card.Size != cardSmall {
				wide = s.Width(s.Fill)
			}
			return s.Of(s.Left(at.box.X), s.Top(at.box.Y), wide, s.Height(at.box.H))
		}), s.Dynamic(a.cardMoves(name)))
	a.lift.cells[name] = cell
	cell.Children(func() {
		// The toolkit draws a copy of what is dragged under the pointer, which
		// is this box: it is clear while the window draws the card itself.
		inside := ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.When(func() bool { return a.lift.name.Get() == name }, s.Opacity(0)))
		inside.OnDragging(func(on bool) {
			if !on {
				a.endDrag(name)
			}
		})
		inside.DragFrom(func() any { return a.pickUp(name) }).Children(func() {
			card := ui.NewMemo(func() CardPref { return spot.Get().card })
			a.cardButton(card)
			ui.Show(func() bool { return !a.smallOnly(card.Get()) }, func() { a.cardCorner(card) })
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
func (a *App) cardMoves(name string) func() s.Attr {
	match := cardMatch{a.convID(), name}
	flies := ui.Animate(&ui.Transition{Animation: sizeMotion, Position: true, Size: true, Match: match})
	yields := ui.Animate(&ui.Transition{Animation: cardMotion, Position: true, Size: true, Match: match})
	stays := s.Of(ui.Animate(&ui.Transition{Animation: cardMotion, Position: true, Size: true, Opacity: true}), s.Background(a.look.fill), s.BorderColor(s.Transparent))
	return func() s.Attr {
		switch a.lift.name.Get() {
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
func (a *App) cardButton(card ui.Reader[CardPref]) {
	now := card.Peek()
	face := a.face(a.conv(), now)
	b := ui.ButtonBase().Key("card-"+now.Name).Label(face.title+" card").Style(s.Width(s.Fill), s.Height(s.Fill), s.Radius(radiusControl),
		s.When(func() bool { return a.onRow.Get() == "" }, ground))
	b.Children(func() { ui.DynamicOn(func() CardPref { return lookOf(card.Get()) }, a.cardInside) })
	a.contextMenu(b, func(m *letterMenu) { a.cardMenu(m, card.Peek()) })
	b.OnClick(func() { a.openCard(now.Name) })
}

// openCard opens what a click on a card leads to.
func (a *App) openCard(name string) {
	a.openInspection(inspectionTarget{card: name})
}

// cardMenu fills the menu of a card: the sizes it has where it stands, which
// are off while it stands as one line for want of room, and the way to the
// other place.
func (a *App) cardMenu(m *letterMenu, card CardPref) {
	if steps := a.semantic().Steps; card.Name == cardProgress && len(steps) > 0 {
		c := ui.Current()
		m.Item("Copy checklist", ui.KeyC).Icon(menuChecklist).OnClick(func() { c.WriteClipboard(progressMarkdown(steps)) })
		m.Separator()
	}
	for _, size := range cardSizes[card.Place] {
		m.Item(sizeNames[size], sizeKeys[size]).Radio(card.Size == size).Disabled(a.smallOnly(card)).OnClick(func() {
			a.setCard(CardPref{Name: card.Name, Place: card.Place, Size: size})
		})
	}
	m.Separator()
	if card.Place == placeComposer {
		m.Item("Move to the sidebar", ui.KeyV).Icon(iconOverview).OnClick(func() { a.setCard(a.prefs.Peek().card(card.Name).in(placeSidebar)) })
	} else {
		m.Item("Move over the composer", ui.KeyV).OnClick(func() { a.setCard(card.in(placeComposer)) })
	}
}
