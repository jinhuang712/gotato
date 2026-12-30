package window

import (
	"slices"
	"strings"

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
	// sized is the card that the person sized or put over the composer last.
	sized *ui.Signal[string]
	// squeezed are the cards over the composer that stand as one line for want
	// of room, and none until followRoom reads the room.
	squeezed ui.Reader[[]string]
	// composerHeight tracks the laid-out height of the composer card slot.
	composerHeight *ui.Signal[float32]
}

func newCardsView(a *App) cardsView {
	return cardsView{
		a: a, onRow: ui.NewSignal(""), sized: ui.NewSignal(""),
		squeezed: ui.NewSignalFunc[[]string](nil, nil), composerHeight: ui.NewSignal(float32(0)),
	}
}

// setCard keeps where the person put a card and the size they gave it. A
// card that goes to the sidebar opens it, so that the card stays in view.
func (v *cardsView) setCard(card CardPref) {
	before := v.a.prefs.Peek().card(card.Name)
	v.sized.Set(card.Name)
	v.a.prefs.change(func(p *Prefs) { putCard(p, card) })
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
		ui.Watch(func() float32 { return size.Get().Height }, func(h, _ float32) { v.composerHeight.Set(h) })
	}
	v.growsTo(field, func() float32 { return heightOf(spots.Get()) }, moved)
	field.Children(func() {
		ui.For(func() []cardMatch {
			var out []cardMatch
			for _, spot := range spots.Get() {
				out = append(out, cardMatch{v.a.convs.currentID(), spot.card.Name})
			}
			return out
		}, func(c cardMatch) cardMatch { return c }, func(c cardMatch) { v.cardCell(c.name, spots) })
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
	height := ui.NewAnimated(ui.Untrack(tall), sizeMotion)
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

// cardMatch is a card of a conversation, which tells it from the others as it
// stands and as it goes from one place to another.
type cardMatch struct{ conv, name string }

// cardCell builds a card where it stands: a click opens its details, a right
// click the menu of its size and its place, a drag takes it elsewhere, and its
// corner resizes it. It has the window's ground, so that a card passes over
// another and not through it. Before there is a Session it only shows.
func (v *cardsView) cardCell(name string, spots ui.Reader[[]cardSpot]) {
	spot := lastSpot(name, spots)
	cell := ui.Box().Key("cell-"+name).Group().Style(s.Position(s.Absolute), cardEdge, s.Overflow(s.Clip), s.Background(colors.canvas), s.Enter(s.Opacity(0)),
		s.Dynamic(func() s.Attr {
			at := spot.Get()
			wide := s.Width(at.box.W)
			if at.card.Size != cardSmall {
				wide = s.Width(s.Fill)
			}
			return s.Of(s.Left(at.box.X), s.Top(at.box.Y), wide, s.Height(at.box.H))
		}), s.Dynamic(v.cardMoves(name)))
	v.a.lift.cells[name] = cell
	card := ui.NewMemo(func() CardPref { return spot.Get().card })
	if v.a.convs.currentPeek() == nil {
		cell.IgnoreInput(true).Children(func() { v.cardShown(ui.Box(), card) })
		return
	}
	v.a.lift.feels(name, cell)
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
			v.cardButton(card)
			ui.Show(func() bool { return !v.smallOnly(card.Get()) }, func() { v.a.lift.cardCorner(card) })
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
	match := cardMatch{ui.Untrack(v.a.convs.currentID), name}
	flies := ui.Animate(&ui.Transition{Animation: sizeMotion, Position: true, Size: true, Match: match})
	yields := ui.Animate(&ui.Transition{Animation: cardMotion, Position: true, Size: true, Match: match})
	stays := s.Of(ui.Animate(&ui.Transition{Animation: cardMotion, Position: true, Size: true, Opacity: true}), s.Background(colors.fill), s.BorderColor(s.Transparent))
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
	b := v.cardShown(ui.ButtonBase(), card).Style(s.Radius(radiusControl), s.When(func() bool { return v.onRow.Get() == "" }, ground))
	v.a.popups.contextMenu(b, func(m *letterMenu) { v.cardMenu(m, card.Peek()) })
	b.OnClick(func() { v.openCard(card.Peek().Name) })
	v.a.lift.presses(card.Peek().Name, b)
}

// cardShown builds what a card shows in the element that stands for it.
func (v *cardsView) cardShown(el ui.Element, card ui.Reader[CardPref]) ui.Element {
	name := card.Peek().Name
	return el.Key("card-"+name).Label(cardOf(name).title+" card").Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.DynamicOn(func() CardPref { return lookOf(card.Get()) }, v.cardInside)
	})
}

// openCard opens what a click on a card leads to.
func (v *cardsView) openCard(name string) {
	v.a.panes.showInspection(inspectionTarget{card: name})
}

// cardMenu fills the menu of a card: the sizes it has where it stands, which
// are off while it stands as one line for want of room, and the way to the
// other place.
func (v *cardsView) cardMenu(m *letterMenu, card CardPref) {
	if steps := ui.Untrack(v.a.convs.plan).steps; card.Name == cardProgress && len(steps) > 0 {
		c := ui.Current()
		m.Item("Copy checklist", ui.KeyC).Icon(iconChecklist).OnClick(func() { c.WriteClipboard(progressMarkdown(steps)) })
		m.Separator()
	}
	smallOnly := ui.Untrack(func() bool { return v.smallOnly(card) })
	for _, size := range cardSizes[card.Place] {
		m.Item(cardSizeLabel(card.Place, size), sizeKeys[size]).Radio(card.Size == size).Disabled(smallOnly).OnClick(func() {
			v.setCard(CardPref{Name: card.Name, Place: card.Place, Size: size})
		})
	}
	m.Separator()
	if card.Place == placeComposer {
		m.Item("Show as panel card", ui.KeyV).Icon(iconOverview).OnClick(func() { v.setCard(v.a.prefs.Peek().card(card.Name).in(placeSidebar)) })
	} else {
		target := card.in(placeComposer)
		label := cardSizeLabel(target.Place, target.Size)
		m.Item("Show as "+strings.ToLower(label), ui.KeyV).OnClick(func() { v.setCard(target) })
	}
}

// cardSizeLabel names the three panel sizes and the two forms above the composer.
func cardSizeLabel(place, size string) string {
	if place == placeSidebar {
		return sizeNames[size]
	}
	if size == cardSmall {
		return "Composer tag"
	}
	return "Composer card"
}
