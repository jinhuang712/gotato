package window

import (
	"cmp"
	"slices"

	"github.com/egoist/mygo/ui"
)

// layout is every card in the order they stand in: as the person left them,
// and a card they never touched at its place in the deck.
func (p Prefs) layout() []CardPref {
	out := slices.Clone(p.Cards)
	for i, kind := range cardDeck() {
		if !slices.ContainsFunc(out, named(kind.name)) {
			out = slices.Insert(out, min(i, len(out)), p.card(kind.name))
		}
	}
	return out
}

// putCard puts a card where card says, in its place in the order.
func putCard(p *Prefs, card CardPref) {
	p.Cards = p.layout()
	p.Cards[slices.IndexFunc(p.Cards, named(card.Name))] = card
}

// named finds a card by its name.
func named(name string) func(CardPref) bool {
	return func(c CardPref) bool { return c.Name == name }
}

// cardSpot is where a card stands, from the corner of its place.
type cardSpot struct {
	card CardPref
	box  ui.Rect
}

// spotsOf lays cards of the given sizes out in a room: side by side as far as
// they fit, and on the next line from there.
func spotsOf(cards []CardPref, sizes []ui.Size, room float32) []cardSpot {
	out := make([]cardSpot, len(cards))
	var x, y, line float32
	for i, size := range sizes {
		if x > 0 && x+size.Width > room {
			x, y, line = 0, y+line+overviewGap, 0
		}
		out[i] = cardSpot{cards[i], ui.Rect{X: x, Y: y, W: size.Width, H: size.Height}}
		x, line = x+size.Width+overviewGap, max(line, size.Height)
	}
	return out
}

// spots lays out the cards at the given width. Composer tags share a row
// below the full-width cards once a Session opens. A binding that calls
// spots follows what the cards say.
func (v *cardsView) spots(place string, cards []CardPref, room float32) []cardSpot {
	held := slices.DeleteFunc(slices.Clone(cards), func(c CardPref) bool { return c.Place != place || !v.speaks(c.Name) })
	for i, c := range held {
		held[i] = v.standing(c)
	}
	if place == placeComposer {
		if v.a.convs.current() == nil {
			held = slices.DeleteFunc(held, func(c CardPref) bool { return c.Size == cardSmall })
		}
		slices.SortStableFunc(held, func(x, y CardPref) int { return cmp.Compare(lineOf(x), lineOf(y)) })
	}
	sizes := make([]ui.Size, len(held))
	for i, c := range held {
		sizes[i] = v.cardSize(c, room)
	}
	if place == placeComposer {
		fitLine(held, sizes, room)
	}
	return spotsOf(held, sizes, room)
}

// lineOf puts the small cards over the composer after the others.
func lineOf(c CardPref) int {
	if c.Size == cardSmall {
		return 1
	}
	return 0
}

// spotOf is the spot of a card among spots.
func spotOf(spots []cardSpot, name string) (cardSpot, bool) {
	i := slices.IndexFunc(spots, func(at cardSpot) bool { return at.card.Name == name })
	if i < 0 {
		return cardSpot{}, false
	}
	return spots[i], true
}

// fitLine makes the small cards over the composer fit into one line: the
// progress gives way, since the Agent's step is as long as it wrote it. Where
// that would leave it less than stepLeast, the cards take another line, and
// the progress keeps its width, up to the room's, since giving way no longer
// saves a line.
func fitLine(cards []CardPref, sizes []ui.Size, room float32) {
	all := float32(-overviewGap)
	for i, size := range sizes {
		if cards[i].Size == cardSmall {
			all += size.Width + overviewGap
		}
	}
	i := slices.IndexFunc(cards, named(cardProgress))
	if i < 0 || cards[i].Size != cardSmall || all <= room {
		return
	}
	if given := sizes[i].Width - (all - room); given >= stepLeast {
		sizes[i].Width = given
		return
	}
	sizes[i].Width = min(sizes[i].Width, room)
}

// stepLeast is the least width of the progress in the line of small cards.
const stepLeast = 120

// speaks reports whether a card has something to say of the open conversation,
// or always shows.
func (v *cardsView) speaks(name string) bool {
	kind := cardOf(name)
	return kind.always() || v.a.convs.current() != nil && kind.speaks(v.a)
}

// cardSize is how large a card is in a place of the given width.
func (v *cardsView) cardSize(c CardPref, room float32) ui.Size {
	switch {
	case c.Size != cardSmall:
		return ui.Size{Width: room, Height: 2*cardBorder + 2*cardPadY + cardHead + cardOf(c.Name).tall(v.a, c, room)}
	case c.Place == placeComposer:
		return ui.Size{Width: 2*cardBorder + 2*smallPad + cardLineExtra + cardOf(c.Name).line(v.a), Height: controlHeight}
	default:
		return ui.Size{Width: cardHalf, Height: cardLow}
	}
}

// arrange is the cards with one of them put where, of all the spots it could
// have in its place, its own is nearest to center, which counts from the
// corner of the place.
func (v *cardsView) arrange(cards []CardPref, card CardPref, room float32, center ui.Point) []CardPref {
	others := slices.DeleteFunc(slices.Clone(cards), named(card.Name))
	var best []CardPref
	var least float32
	for i := range len(others) + 1 {
		tried := slices.Insert(slices.Clone(others), i, card)
		spot, ok := spotOf(v.spots(card.Place, tried, room), card.Name)
		if !ok {
			continue
		}
		far := squareApart(center, ui.Point{X: spot.box.X + spot.box.W/2, Y: spot.box.Y + spot.box.H/2})
		if best == nil || far < least {
			best, least = tried, far
		}
	}
	return best
}

// squareApart is how far two points are from each other, squared.
func squareApart(p, q ui.Point) float32 { return (p.X-q.X)*(p.X-q.X) + (p.Y-q.Y)*(p.Y-q.Y) }

// placeGrid is the layout of the table of a card, which takes three columns over
// the composer until its width is known.
func (v *cardsView) placeGrid(card string) gridLayout {
	return func(width float32) grid {
		if width == 0 && v.a.prefs.Peek().card(card).Place == placeComposer {
			return gridOf(tableThree)
		}
		return gridOf(width)
	}
}
