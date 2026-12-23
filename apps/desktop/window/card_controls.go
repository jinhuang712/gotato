package window

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The leading mark and the action each take one slot. On a single line
// the action also clears the resize grip.
const (
	cardIconSlot    = iconSize + gapTight
	cardActionInset = cornerSize - smallPad
	cardLineExtra   = 2*cardIconSlot + cardActionInset
)

var (
	iconDots    = icon(`<path stroke-width="2.7" d="M5.5 3v.01M10.5 3v.01M5.5 8v.01M10.5 8v.01M5.5 13v.01M10.5 13v.01"/>`)
	iconGrip    = icon(`<path stroke-width="4" d="M3 13 13 3"/>`)
	cardHint    = s.Of(s.Opacity(0), cardActive(s.Opacity(1)))
	cardHeading = s.Of(s.Padding(0, 0, 0, cardIconSlot), cardActive(s.Padding(0, cardIconSlot)))
)

func cardActive(attr s.Attr) s.Attr {
	return s.Of(s.GroupHover(attr), s.GroupFocusWithin(attr))
}

// cardControls marks the card's drag and click actions. The entire card
// remains the target for both.
func (v *cardsView) cardControls(card CardPref) {
	left, right, top := float32(cardPadX), float32(cardPadX), float32(cardPadY)+(cardHead-iconSize)/2
	if card.Size == cardSmall {
		if card.Place == placeComposer {
			left, right, top = smallPad, cornerSize, (controlHeight-2*cardBorder-iconSize)/2
		} else {
			// Leave room for the longest title in half a row.
			right = gapTight
		}
	}
	mark := s.Of(s.Width(iconSize), s.Height(iconSize), s.NoShrink(true), s.TextColor(v.a.look.text2))
	ui.Box().Style(mark, s.Position(s.Absolute), s.Left(left), s.Top(top), s.Cursor(s.CursorGrab)).Children(func() {
		ui.Icon(cardOf(card.Name).icon).Style(mark, cardActive(s.Opacity(0)))
		ui.Icon(iconDots).Style(mark, s.Position(s.Absolute), cardHint)
	})
	ui.Icon(iconExpand).Style(mark, s.Position(s.Absolute), s.Right(right), s.Top(top), cardHint)
}
