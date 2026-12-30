package window

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The measures of a card, in points.
const (
	// cardPadX and cardPadY are the room inside a card.
	cardPadX = 12
	cardPadY = 10
	// cardBorder is the width of the line around a card.
	cardBorder = 1
	// cardLow is the height of a small card, and cardHalf its width: two of
	// them fill a row of the sidebar.
	cardLow  = 88
	cardHalf = (overviewWidth - 2*overviewPad - overviewGap) / 2
	// smallPad is the room left and right in a small card over the composer, and
	// smallEnd what its words keep free at the right for the squares that resize it.
	smallPad = 10
	smallEnd = 13
	// cardBand is the height a small card leaves its figure: what is left of
	// cardLow under the padding, the title and one line under the figure. The
	// figure stands at the foot of the band, so that it is at one height in
	// every card whether a line follows it or not.
	cardBand = cardLow - 2*cardPadY - 2*cardHead
)

// cardEdge is the look of every card: a line around it, cardBorder wide, and no
// ground.
var cardEdge = s.Of(s.Radius(radiusControl), s.BorderWidth(cardBorder), s.BorderColor(colors.line2))

// cardPad is the room inside a card of one size in one place.
func cardPad(card CardPref) s.Attr {
	if card.Size == cardSmall && card.Place == placeComposer {
		return s.Padding(0, smallEnd, 0, smallPad+cardIconSlot)
	}
	return s.Padding(cardPadY, cardPadX)
}

// cardInside builds what a card of the open conversation shows, inside its
// edge, or what one that always shows has before there is any.
func (v *cardsView) cardInside(card CardPref) {
	ui.Column().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Width(s.Fill), s.Height(s.Fill), cardPad(card), cardFades).Children(func() {
		kind := cardOf(card.Name)
		if cv := v.a.convs.currentPeek(); cv != nil || kind.always() {
			kind.body(v.a, cv, card)
			v.a.lift.cardControls(card)
		}
	})
}

// cardFades has what a card shows at one size fade into what it shows at the
// next.
var cardFades = s.Of(s.Enter(s.Opacity(0)), s.Exit(s.Opacity(0)), ui.Animate(&ui.Transition{Animation: fadeMotion, Opacity: true}))

// lookOf is the card as its look has it: a large card looks the same in both
// places, so that nothing in it changes on the way. The progress keeps its
// place, since a finished one is its header alone over the composer.
func lookOf(card CardPref) CardPref {
	if card.Size != cardSmall && card.Name != cardProgress {
		card.Place = ""
	}
	return card
}
