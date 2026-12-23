package window

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The measures of a card, in points.
const (
	// cardPadX and cardPadY are the room inside a card, and cardHead is the
	// height of its first line.
	cardPadX = 12
	cardPadY = 10
	cardHead = 16
	// cardBorder is the width of the line around a card.
	cardBorder = 1
	// cardLow is the height of a small card, and cardHalf its width: two of
	// them fill a row of the sidebar.
	cardLow  = 88
	cardHalf = (overviewWidth - 2*overviewPad - overviewGap) / 2
	// smallPad is the room left and right in a small card over the composer.
	smallPad = 10
	// cardBand is the height a small card leaves its figure: what is left of
	// cardLow under the padding, the title and one line under the figure. The
	// figure stands at the foot of the band, so that it is at one height in
	// every card whether a line follows it or not.
	cardBand = cardLow - 2*cardPadY - 2*cardHead
	// sizeCardFigure is the figure of a small card.
	sizeCardFigure = 26
	// trackFigure sets the figure of a small card tight.
	trackFigure = -0.4
)

// cardEdge is the look of every card: a line around it, cardBorder wide, and no
// ground.
var cardEdge = s.Of(s.Radius(radiusControl), s.BorderWidth(cardBorder), s.BorderColor(colors.line2))

// cardPad is the room inside a card of one size in one place.
func cardPad(card CardPref) s.Attr {
	if card.Size == cardSmall && card.Place == placeComposer {
		return s.Of(s.Padding(0, smallPad, 0, smallPad+cardIconSlot), cardActive(s.Padding(0, cornerSize+cardIconSlot, 0, smallPad+cardIconSlot)))
	}
	return s.Padding(cardPadY, cardPadX)
}

// cardInside builds what a card of the open conversation shows, inside its
// edge.
func (v *cardsView) cardInside(card CardPref) {
	ui.Column().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Width(s.Fill), s.Height(s.Fill), cardPad(card), cardFades).Children(func() {
		if cv := v.a.convs.current(); cv != nil {
			cardOf(card.Name).body(v.a, cv, card)
			v.cardControls(card)
		}
	})
}

// cardFades has what a card shows at one size fade into what it shows at the
// next.
var cardFades = s.Of(s.Enter(s.Opacity(0)), s.Exit(s.Opacity(0)), ui.Animate(&ui.Transition{Animation: fadeMotion, Opacity: true}))

// lookOf is the card as its look has it: a large card looks the same in both
// places, so that nothing in it changes on the way.
func lookOf(card CardPref) CardPref {
	if card.Size != cardSmall {
		card.Place = ""
	}
	return card
}
