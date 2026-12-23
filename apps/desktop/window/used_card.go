package window

import (
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/timeline"
)

// smallRoom is the width inside a small card of the sidebar, which its icons
// with their counts stand in.
const smallRoom = cardHalf - 2*cardBorder - 2*cardPadX

// ledgerView is what the open conversation used, extensions and sources, and the
// cards that show it.
type ledgerView struct {
	kit

	convs *conversations
	cards *cardsView

	// extensions and sources are what the conversation used, nil while it used
	// none.
	extensions, sources *ui.Memo[*usedCard]
}

// newLedgerView makes the view of what the open conversation used. It holds
// nothing to read until follow has made its memos, which belong to the window that
// builds.
func newLedgerView(k kit, convs *conversations, cards *cardsView) ledgerView {
	return ledgerView{kit: k, convs: convs, cards: cards}
}

// follow keeps what the open conversation used, so that the cards read it again
// as it changes and not on every Event.
func (v *ledgerView) follow() {
	ledger := ui.NewMemoFunc(func() timeline.Ledger {
		if cv := v.convs.current(); cv != nil {
			return cv.state().Ledger()
		}
		return timeline.Ledger{}
	}, sameLedger)
	v.extensions = usedMemo(ledger, usedExtensions)
	v.sources = usedMemo(ledger, usedSources)
}

// sameLedger reports whether two ledgers hold the same skills and sources, which the cards of what the conversation used show.
func sameLedger(x, y timeline.Ledger) bool {
	return slices.Equal(x.Skills, y.Skills) && slices.Equal(x.Sources, y.Sources)
}

// usedMemo follows one of the cards of what the conversation used: nil while it
// holds nothing.
func usedMemo(ledger *ui.Memo[timeline.Ledger], of func(timeline.Ledger) usedCard) *ui.Memo[*usedCard] {
	return ui.NewMemoFunc(func() *usedCard {
		if card := of(ledger.Get()); card.total > 0 {
			return &card
		}
		return nil
	}, samePtr[usedCard])
}

// samePtr reports whether two values that are made anew are the same by what
// they hold.
func samePtr[T any](x, y *T) bool {
	return x == y || (x != nil && y != nil && reflect.DeepEqual(*x, *y))
}

// iconSources is the icon of the sources.
var iconSources = icon(`<path d="M9.2 6.8a3.2 3.2 0 0 0-4.5 0L2.9 8.6a3.2 3.2 0 1 0 4.5 4.5l1.4-1.4M6.8 9.2a3.2 3.2 0 0 0 4.5 0l1.8-1.8a3.2 3.2 0 0 0-4.5-4.5L7.2 4.3"/>`)

// usedList is what tells the cards of what the conversation used apart: the name,
// the title and the icon, and what it used of them.
type usedList struct {
	card, title string
	icon        *ui.SVG
	used        func(v *ledgerView) *ui.Memo[*usedCard]
}

func (v *ledgerView) usedExtensions() *ui.Memo[*usedCard] { return v.extensions }
func (v *ledgerView) usedSources() *ui.Memo[*usedCard]    { return v.sources }

// kind is a card of what the conversation used, extensions or sources: how
// many, and the kinds with icons small, a line to a kind from the medium size
// on, and in the large one every item. A click opens the items in groups.
func (l usedList) kind() cardKind {
	return cardKind{
		name: l.card, title: l.title, icon: l.icon, place: placeSidebar, size: cardSmall,
		speaks: func(a *App) bool { return l.used(&a.used).Get() != nil },
		body: func(a *App, _ *conversation, card CardPref) {
			ui.DynamicOn(l.used(&a.used).Get, func(u *usedCard) { a.used.listedFace(card, l, u) })
		},
		tall: func(a *App, card CardPref, wide float32) float32 {
			return listedBody(l.used(&a.used).Get(), card, wide)
		},
		line: func(a *App) float32 { return a.used.listedWidth(l) },
		page: cardPage{view: func(a *App, _ *conversation, _ string) chartView {
			return listPage(func() { a.used.listedDetails(l) })
		}},
	}
}

// listedFace builds what a card of what the conversation used shows at its
// size.
func (v *ledgerView) listedFace(card CardPref, l usedList, u *usedCard) {
	if u == nil {
		return
	}
	tallies := v.usedTallies(u)
	switch {
	case card.Size == cardMedium:
		v.headLine(l.title, v.totalFigure(strconv.Itoa(u.total)))
		rows := make([]tableRow, len(u.kinds))
		for i, k := range u.kinds {
			rows[i] = tableRow{mark: v.glyph(usedMarks[k.name]), name: k.name, value: strconv.Itoa(k.count)}
		}
		v.table(mediumGrid.look(rows), listOver, rows)
	case card.Size == cardLarge:
		v.headLine(l.title, v.totalFigure(strconv.Itoa(u.total)))
		v.cards.rowsBox(l.card, func(columns func() int) { v.listedList(l, columns) })
	case card.Place == placeComposer:
		v.lineFace(l.title, tallies)
	default:
		fit, gap, apart := smallFits(tallies, u.total)
		v.smallFaceWith(l.title, u.total, fit, gap, apart)
	}
}

// usedTallies are the kinds of what the conversation used, each as its icon
// and its count.
func (v *ledgerView) usedTallies(u *usedCard) []tally {
	out := make([]tally, len(u.kinds))
	for i, k := range u.kinds {
		out[i] = tally{usedMarks[k.name], v.look.text2, k.count, strings.ToLower(k.name)}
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
		wide += kindSmall + gap + textWidth(strconv.Itoa(t.n), sizeCaption)
	}
	return wide
}

// listedList builds the items of a large card, a few of them in view.
func (v *ledgerView) listedList(l usedList, columns func() int) {
	rowList(func() []usedItem {
		if u := l.used(v).Get(); u != nil {
			return u.items
		}
		return nil
	}, columns, listShown, func(it usedItem) { v.cards.usedCell(l.card, it) })
}

// listedDetails builds what a click on the card opens: every item, a line each,
// under the heading of its kind.
func (v *ledgerView) listedDetails(l usedList) {
	used := l.used(v)
	ui.Show(func() bool { return used.Get() != nil }, func() {
		groupList(&v.kit, func() []rowGroup[usedItem] { return usedGroups(used.Get()) }, usedItem.key, func(it usedItem) { v.cards.usedLine(l.card, it, pageHost(it)) })
	}, func() { v.label("Nothing yet") })
}

// usedGroups are the items the conversation used under their kinds, each kind
// in the order of the items.
func usedGroups(u *usedCard) []rowGroup[usedItem] {
	if u == nil {
		return nil
	}
	out := make([]rowGroup[usedItem], len(u.kinds))
	for i, k := range u.kinds {
		out[i] = rowGroup[usedItem]{name: k.name, count: k.count, rows: slices.DeleteFunc(slices.Clone(u.items), func(it usedItem) bool { return it.kind != k.name })}
	}
	return out
}

// pageHost reads the host of a web page, and is nil for any other item.
func pageHost(it usedItem) func() string {
	if it.address == "" {
		return nil
	}
	return func() string { return it.detail }
}

// listedBody is the height of what a medium or large card of what the
// conversation used, of the given width, shows under its title.
func listedBody(u *usedCard, c CardPref, wide float32) float32 {
	if u == nil {
		return 0
	}
	if c.Size == cardMedium {
		return listOver + float32(len(u.kinds))*kindRow
	}
	return listOver + listHeight(len(u.items), listColumns(inside(wide)), listShown) - listTrim
}

// listedWidth is the width of what the small card over the composer says.
func (v *ledgerView) listedWidth(l usedList) float32 {
	u := l.used(v).Get()
	if u == nil {
		return 0
	}
	return tallyWidth(l.title, v.usedTallies(u))
}
