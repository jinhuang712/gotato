package window

import (
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
)

// smallRoom is the width inside a small card of the sidebar, which its icons
// with their counts stand in.
const smallRoom = cardHalf - 2 - 2*cardPadX

// usedList names a card of what the conversation used.
type usedList struct {
	card, title string
}

// usedListOf is the usedList of the card of the given name.
func usedListOf(card string) usedList {
	switch card {
	case cardFiles:
		return usedList{card, "Files"}
	case cardExtensions:
		return usedList{card, "Extensions"}
	default:
		return usedList{card, "Sources"}
	}
}

// listedCard is a card of what the conversation used, files, extensions or
// sources: how many, and the kinds with icons small, a line to a kind from the
// medium size on, and in the large one every item. A click opens the kinds in
// words and the items.
func (a *App) listedCard(card CardPref) cardFace {
	l := usedListOf(card.Name)
	return cardFace{
		title: l.title,
		body: func() {
			ui.DynamicOn(a.usage.listed(card.Name).Get, func(u *usedCard) { a.listedFace(card, l, u) })
		},
		details: func() { a.listedDetails(l) },
	}
}

// listedFace builds what a card of what the conversation used shows at its
// size.
func (a *App) listedFace(card CardPref, l usedList, u *usedCard) {
	if u == nil {
		return
	}
	tallies := a.usedTallies(u)
	switch {
	case card.Size == cardMedium:
		a.headLine(l.title, a.totalFigure(fmt.Sprint(u.Total)))
		rows := make([]tableRow, len(u.Kinds))
		for i, k := range u.Kinds {
			rows[i] = tableRow{mark: a.glyph(usedMarks[k.Name]), name: k.Name, value: fmt.Sprint(k.Count)}
		}
		a.table(mediumGrid.look(rows), filesOver, rows)
	case card.Size == cardLarge:
		a.headLine(l.title, a.totalFigure(fmt.Sprint(u.Total)))
		a.rowsBox(l.card, func(columns func() int) { a.listedList(l.card, columns, filesShown) })
	case card.Place == placeComposer:
		a.lineFace(l.title, tallies)
	default:
		fit, gap, apart := smallFits(tallies, u.Total)
		a.smallFaceWith(l.title, u.Total, fit, gap, apart)
	}
}

// usedTallies are the kinds of what the conversation used, each as its icon
// and its count.
func (a *App) usedTallies(u *usedCard) []tally {
	out := make([]tally, len(u.Kinds))
	for i, k := range u.Kinds {
		out[i] = tally{usedMarks[k.Name], a.look.text2, k.Count, strings.ToLower(k.Name)}
	}
	return out
}

// smallFits are the tallies that a small card of the sidebar has room for, with
// the room between them: all of them, or where they do not fit in one line, the
// three largest, in their order, and the larger sizes tell the rest. The room is
// that of the kinds the card counts, so that the three that stay keep the tight
// gaps their two-digit counts need.
func smallFits(tallies []tally, total int) (fit []tally, gap, apart float32) {
	gap, apart = smallGaps(total, len(tallies))
	if len(tallies) <= tightKinds || tallyRun(tallies, gap, apart) <= smallRoom {
		return tallies, gap, apart
	}
	largest := slices.Clone(tallies)
	slices.SortStableFunc(largest, func(x, y tally) int { return y.n - x.n })
	largest = largest[:tightKinds]
	return slices.DeleteFunc(slices.Clone(tallies), func(t tally) bool { return !slices.Contains(largest, t) }), gap, apart
}

// tallyRun is the width of tallies in one line of the small size, with gap
// between an icon and its count and apart between two tallies.
func tallyRun(tallies []tally, gap, apart float32) float32 {
	wide := apart * float32(len(tallies)-1)
	for _, t := range tallies {
		wide += kindSmall + gap + textWidth(fmt.Sprint(t.n), sizeCaption)
	}
	return wide
}

// listedList builds every item the conversation used of a card, at most shown of
// them in view.
func (a *App) listedList(card string, columns func() int, shown int) {
	rowList(a, func() ([]usedItem, int) {
		if u := a.usage.listed(card).Get(); u != nil {
			return u.Items, 0
		}
		return nil, 0
	}, columns, shown, func(it usedItem) { a.usedCell(card, it) })
}

// listedDetails builds what a click on the card opens: every item, a line each,
// under the heading of its kind.
func (a *App) listedDetails(l usedList) {
	used := a.usage.listed(l.card)
	ui.Show(func() bool { return used.Get() != nil }, func() {
		groupList(a, func() []rowGroup[usedItem] { return usedGroups(used.Get()) }, usedItem.key, func(it usedItem) { a.usedLine(l.card, it, pageHost(it)) })
	}, func() { a.label("Nothing yet") })
}

// usedGroups are the items the conversation used under their kinds, each kind
// in the order of the items.
func usedGroups(u *usedCard) []rowGroup[usedItem] {
	if u == nil {
		return nil
	}
	out := make([]rowGroup[usedItem], len(u.Kinds))
	for i, k := range u.Kinds {
		out[i] = rowGroup[usedItem]{name: k.Name, count: k.Count, rows: slices.DeleteFunc(slices.Clone(u.Items), func(it usedItem) bool { return it.Kind != k.Name })}
	}
	return out
}

// pageHost reads the host of a web page, and is nil for any other item.
func pageHost(it usedItem) func() string {
	if it.Address == "" {
		return nil
	}
	return func() string { return it.Detail }
}

// listedBody is the height of what a medium or large card of what the
// conversation used, of the given width, shows under its title.
func (a *App) listedBody(c CardPref, wide float32) float32 {
	u := a.usage.listed(c.Name).Get()
	if u == nil {
		return 0
	}
	if c.Size == cardMedium {
		return filesOver + float32(len(u.Kinds))*kindRow
	}
	return filesOver + filesHeight(len(u.Items), fileColumns(inside(wide)), filesShown) - filesTrim
}

// listedWidth is the width of what the small card over the composer says.
func (a *App) listedWidth(card string) float32 {
	u := a.usage.listed(card).Get()
	if u == nil {
		return 0
	}
	return tallyWidth(usedListOf(card).title, a.usedTallies(u), func(text string) float32 { return textWidth(text, sizeCaption) })
}
