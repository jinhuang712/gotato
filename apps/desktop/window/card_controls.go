package window

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// cardLineExtra is the room a card on a single line has besides its words: the
// slot of its leading mark, the action with the room around it, and what the end
// of the line keeps free over smallPad.
const cardLineExtra = cardIconSlot + iconSmall + 2*gapLoose + smallEnd - smallPad

var (
	cardHeading = s.Padding(0, 0, 0, cardIconSlot)
	// cardHint is how the action of a card shows: with the pointer or the
	// keyboard anywhere in the card.
	cardHint = s.Of(s.Opacity(0), cardActive(s.Opacity(1)), ui.Animate(&ui.Transition{Animation: fadeMotion, Opacity: true}))
)

// cardRest is how what stands in the place of the action shows: until the action
// does.
var cardRest = s.Of(cardActive(s.Opacity(0)), ui.Animate(&ui.Transition{Animation: fadeMotion, Opacity: true}))

func cardActive(attr s.Attr) s.Attr {
	return s.Of(s.GroupHover(attr), s.GroupFocusWithin(attr))
}

// cardControls marks the card's drag action, and its click action in a card that
// is too narrow to have it beside its title. The entire card remains the target
// for both.
func (l *lifting) cardControls(card CardPref) {
	left, top := float32(cardPadX), float32(cardPadY)+(cardHead-iconSize)/2
	if card.Size == cardSmall && card.Place == placeComposer {
		left, top = smallPad, (controlHeight-2*cardBorder-iconSize)/2
	}
	mark := s.Of(s.Width(iconSize), s.Height(iconSize), s.NoShrink(true), s.TextColor(colors.text2))
	ui.Box().Style(mark, s.Position(s.Absolute), s.Left(left), s.Top(top), s.Cursor(s.CursorGrab)).Children(func() {
		l.cardLead(card.Name, mark)
	})
	if card.Size == cardSmall && card.Place == placeSidebar {
		// Leave room for the longest title in half a row.
		expandHint().Style(s.Position(s.Absolute), s.Right(gapTight), s.Top(top+(iconSize-iconSmall)/2))
	}
}

// expandHint builds the mark of what a click on a card does. It keeps its room
// while it does not show, so that nothing beside it moves.
func expandHint() ui.Element {
	return ui.Icon(iconExpand).Style(s.Width(iconSmall), s.Height(iconSmall), s.NoShrink(true), s.TextColor(colors.muted), cardHint)
}
