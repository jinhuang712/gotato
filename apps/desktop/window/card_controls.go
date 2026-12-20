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
	cardDots  = icon(`<path stroke-width="2.7" d="M5.5 3v.01M10.5 3v.01M5.5 8v.01M10.5 8v.01M5.5 13v.01M10.5 13v.01"/>`)
	cardGrip  = icon(`<path stroke-width="4" d="M3 13 13 3"/>`)
	cardGear  = icon(`<circle cx="8" cy="8" r="2"/><path d="m6.6 2 .4-1h2l.6 1.8 1.4.8 1.8-.4 1.1 1.9-1.2 1.4v2.8l1.2 1.4-1.1 1.9-1.8-.4-1.4.8-.6 1.8H7L6.4 13 5 12.2l-1.8.4-1.1-1.9 1.2-1.4V6.5L2.1 5.1l1.1-1.9 1.8.4 1.4-.8Z"/>`)
	cardIcons = map[string]*ui.SVG{
		cardContext:    menuLayers,
		cardProgress:   menuChecklist,
		cardChanged:    iconToolEdit,
		cardTasks:      iconToolBash,
		cardCost:       icon(`<circle cx="8" cy="8" r="5.6"/><path d="M9.8 6.3C9.5 5.6 8.8 5.3 8 5.3c-1 0-1.8.5-1.8 1.3 0 1.9 3.7.9 3.7 2.8 0 .8-.8 1.3-1.9 1.3-.9 0-1.6-.4-1.9-1.1M8 4.2v1.1M8 10.7v1.1"/>`),
		cardCache:      icon(`<ellipse cx="8" cy="4.5" rx="5.2" ry="2.2"/><path d="M2.8 4.5v7c0 3 10.4 3 10.4 0v-7M2.8 8c0 3 10.4 3 10.4 0"/>`),
		cardSpeed:      icon(`<path d="M3 12a6 6 0 1 1 10 0M8 10l3-4"/><circle cx="8" cy="10" r=".8"/>`),
		cardFiles:      iconFolder,
		cardExtensions: iconModels,
		cardSources:    icon(`<path d="M9.2 6.8a3.2 3.2 0 0 0-4.5 0L2.9 8.6a3.2 3.2 0 1 0 4.5 4.5l1.4-1.4M6.8 9.2a3.2 3.2 0 0 0 4.5 0l1.8-1.8a3.2 3.2 0 0 0-4.5-4.5L7.2 4.3"/>`),
		cardMCP:        iconToolOther,
	}
	cardHint    = s.Of(s.Opacity(0), cardActive(s.Opacity(1)))
	cardHeading = s.Of(s.Padding(0, 0, 0, cardIconSlot), cardActive(s.Padding(0, cardIconSlot)))
)

func cardIcon(name string) *ui.SVG { return cardIcons[name] }

func cardActive(attr s.Attr) s.Attr {
	return s.Of(s.GroupHover(attr), s.GroupFocusWithin(attr))
}

// cardControls marks the card's drag and click actions. The entire card
// remains the target for both.
func (a *App) cardControls(card CardPref) {
	left, right, top := float32(cardPadX), float32(cardPadX), float32(cardPadY)+(cardHead-iconSize)/2
	if card.Size == cardSmall {
		if card.Place == placeComposer {
			left, right, top = smallPad, cornerSize, (controlHeight-2-iconSize)/2
		} else {
			// Leave room for the longest title, “Changed files”, in half a row.
			right = gapTight
		}
	}
	action := iconExpand
	if card.Name == cardMCP {
		action = cardGear
	}
	mark := s.Of(s.Width(iconSize), s.Height(iconSize), s.NoShrink(true), s.TextColor(a.look.text2))
	ui.Box().Style(mark, s.Position(s.Absolute), s.Left(left), s.Top(top), s.Cursor(s.CursorGrab)).Children(func() {
		ui.Icon(cardIcon(card.Name)).Style(mark, cardActive(s.Opacity(0)))
		ui.Icon(cardDots).Style(mark, s.Position(s.Absolute), cardHint)
	})
	ui.Icon(action).Style(mark, s.Position(s.Absolute), s.Right(right), s.Top(top), cardHint)
}
