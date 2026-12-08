package window

import (
	"cmp"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// layout is every card in the order they stand in: as the person left them,
// and a card they never touched at its place among cardNames.
func (p Prefs) layout() []CardPref {
	out := slices.Clone(p.Cards)
	for i, name := range cardNames {
		if !slices.ContainsFunc(out, named(name)) {
			out = slices.Insert(out, min(i, len(out)), p.card(name))
		}
	}
	return out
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

// spots lays the cards out that stand in a place of the given width. Over the
// composer the small ones stand in one line, under the others. A binding that
// calls it follows what the cards say.
func (a *App) spots(place string, cards []CardPref, room float32) []cardSpot {
	held := slices.DeleteFunc(slices.Clone(cards), func(c CardPref) bool { return c.Place != place || !a.speaks(c.Name) })
	if place == placeComposer {
		slices.SortStableFunc(held, func(x, y CardPref) int { return cmp.Compare(lineOf(x), lineOf(y)) })
	}
	sizes := make([]ui.Size, len(held))
	for i, c := range held {
		sizes[i] = a.cardSize(c, room)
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
// that leaves it less than stepLeast, the cards take another line.
func fitLine(cards []CardPref, sizes []ui.Size, room float32) {
	all := float32(-overviewGap)
	for i, size := range sizes {
		if cards[i].Size == cardSmall {
			all += size.Width + overviewGap
		}
	}
	if i := slices.IndexFunc(cards, named(cardProgress)); i >= 0 && cards[i].Size == cardSmall && all > room {
		sizes[i].Width = min(sizes[i].Width, max(stepLeast, sizes[i].Width-(all-room)))
	}
}

// stepLeast is the least width of the progress in the line of small cards.
const stepLeast = 120

// speaks reports whether a card has something to say of the open
// conversation: the progress once the Agent reported a step, and the changed
// files once there is one.
func (a *App) speaks(name string) bool {
	switch {
	case a.conv() == nil:
		return false
	case name == cardProgress:
		return len(a.semantic().Steps) > 0
	case name == cardChanged:
		return a.changes.Get().sum.total().files > 0
	default:
		return true
	}
}

// cardSize is how large a card is in a place of the given width.
func (a *App) cardSize(c CardPref, room float32) ui.Size {
	switch {
	case c.Size != cardSmall:
		return ui.Size{Width: room, Height: 2 + 2*cardPadY + cardHead + a.cardBody(c, room)}
	case c.Place == placeComposer:
		return ui.Size{Width: 2 + 2*smallPad + a.lineWidth(c.Name), Height: controlHeight}
	default:
		return ui.Size{Width: cardHalf, Height: cardLow}
	}
}

// cardBody is the height of what a medium or large card of the given width
// shows under its title.
func (a *App) cardBody(c CardPref, wide float32) float32 {
	large := c.Size == cardLarge
	switch c.Name {
	case cardProgress:
		steps := 1
		if large {
			steps = min(len(a.semantic().Steps), stepsShown)
		}
		return stepsOver + float32(steps)*stepRow
	case cardChanged:
		now := a.changes.Get()
		rows := float32(len(now.sum.held())) * kindRow
		if large {
			rows = filesHeight(len(now.files), fileColumns(wide-2-2*cardPadX), filesShown)
		}
		return filesOver + rows - filesTrim
	default:
		body := float32(cardBarOver + cardBar)
		if held := len(heldParts(a.conv().state().Context())); large && held > 0 {
			body += cardBarUnder + float32((held+1)/2)*cardPart
		}
		return body
	}
}

// lineWidth is the width of what a small card over the composer says.
func (a *App) lineWidth(name string) float32 {
	wide := func(text string, size float32) float32 {
		return float32(int(ui.ShapeText(text, s.Of(s.FontSize(size), s.FontFeatures("tnum")), 0).Width) + 1)
	}
	switch name {
	case cardProgress:
		now := a.progressNow()
		return iconSize + gapLoose + wide(now.step.Label, sizeUI) + gapLoose + wide(now.count(), sizeCaption)
	case cardChanged:
		return filesLineWidth(a.changes.Get().sum, func(text string) float32 { return wide(text, sizeCaption) })
	default:
		figure, of := contextNow{a.conv().state().Context(), a.windowTokens()}.figure()
		return wide("Context", sizeCaption) + gapLoose + wide(figure+" "+of, sizeCaption)
	}
}

// arrange is the cards with one of them put where, of all the spots it could
// have in its place, its own is nearest to center, which counts from the
// corner of the place.
func (a *App) arrange(cards []CardPref, card CardPref, room float32, center ui.Point) []CardPref {
	others := slices.DeleteFunc(slices.Clone(cards), named(card.Name))
	var best []CardPref
	var least float32
	for i := range len(others) + 1 {
		tried := slices.Insert(slices.Clone(others), i, card)
		spot, ok := spotOf(a.spots(card.Place, tried, room), card.Name)
		if !ok {
			continue
		}
		far := apart(center, ui.Point{X: spot.box.X + spot.box.W/2, Y: spot.box.Y + spot.box.H/2})
		if best == nil || far < least {
			best, least = tried, far
		}
	}
	return best
}

// apart is how far two points are from each other, squared.
func apart(p, q ui.Point) float32 { return (p.X-q.X)*(p.X-q.X) + (p.Y-q.Y)*(p.Y-q.Y) }
