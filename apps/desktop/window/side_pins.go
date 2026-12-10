package window

import (
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// iconPin is the pin of the group at the top and of a card in it.
var iconPin = icon(`<path d="M5.6 2.5h4.8M6.4 2.5v3.8L4.6 9.5h6.8L9.6 6.3V2.5M8 9.5v4"/>`)

// pinSize is the size of the pin at the end of a pinned card's place, in
// points.
const pinSize = 11

// split parts the Sessions into those the person pinned and the others.
// A pinned conversation shows once, under Pinned, whatever the filter says:
// its folder no longer shows or counts it.
func (l listing) split(all []contract.SessionInfo) (pins, rest []contract.SessionInfo) {
	if len(l.pinned) == 0 {
		return nil, all
	}
	for _, s := range all {
		if _, ok := l.pinned[s.ID]; ok {
			pins = append(pins, s)
		} else {
			rest = append(rest, s)
		}
	}
	return pins, rest
}

// pinRank is where its state puts a pinned card: what went wrong first, then
// what is finished, what runs, and what says nothing.
func pinRank(state cardState) int {
	return slices.Index(pinOrder[:], state)
}

// pinOrder is the states of a pinned card in the order of their cards.
var pinOrder = [...]cardState{cardFailed, cardDone, cardRunning, cardIdle}

// comparePins orders two pinned Sessions: by what their cards say, and the
// one that changed last first among those that say the same. Pinned is the
// one group whose rows move as a state changes.
func (l listing) comparePins(a, b contract.SessionInfo) int {
	if c := pinRank(stateOf(a, l.seen, l.now)) - pinRank(stateOf(b, l.seen, l.now)); c != 0 {
		return c
	}
	if c := l.pinnedSince(b).Compare(l.pinnedSince(a)); c != 0 {
		return c
	}
	return strings.Compare(a.ID, b.ID)
}

// pinnedSince is when a pinned Session's card last changed what it says,
// else when it was pinned.
func (l listing) pinnedSince(s contract.SessionInfo) time.Time {
	if at := stateSince(s); !at.IsZero() {
		return at
	}
	return l.pinned[s.ID]
}

// pinnedLines are the lines of the group at the top: its header and, unless
// it is folded, its conversations, each with the name of its place. While
// the pointer holds the list, they keep the order held: one pinned since goes
// last, and one that left is gone.
func (l listing) pinnedLines(pins []contract.SessionInfo) []sideItem {
	if len(pins) == 0 {
		return nil
	}
	slices.SortStableFunc(pins, l.comparePins)
	if l.hold != nil {
		at := func(s contract.SessionInfo) int {
			if i := slices.Index(l.hold.pinned, s.ID); i >= 0 {
				return i
			}
			return len(l.hold.pinned)
		}
		slices.SortStableFunc(pins, func(a, b contract.SessionInfo) int { return at(a) - at(b) })
	}
	head := sideItem{kind: itemPinned, key: "pinned", name: "Pinned"}
	if l.pinnedFolded {
		head.folded, head.tally = true, l.tallyOf(pins)
		return []sideItem{head}
	}
	lines := []sideItem{head}
	for _, s := range pins {
		lines = append(lines, sideItem{kind: itemRow, key: s.ID, row: s, sub: l.placeOf(s), pinned: true})
	}
	return lines
}

// heldOrder is the order the list keeps while the pointer moves over it: the
// pinned conversations as they stand, and when every conversation last
// changed. A card that a change sends elsewhere then never slides out from
// under a click.
type heldOrder struct {
	pinned []string
	clock  map[string]time.Time
}

// holdRest is how long a pointer at rest still holds the list. A pointer
// parked on the sidebar while the person types holds nothing.
const holdRest = 1500 * time.Millisecond

// orderHold keeps the list's order still while the pointer moves over it,
// until the pointer leaves or rests.
type orderHold struct {
	held   *ui.Signal[*heldOrder]
	cancel func()
}

// newOrderHold returns a hold that holds nothing.
func newOrderHold() orderHold {
	return orderHold{held: ui.NewSignal[*heldOrder](nil), cancel: func() {}}
}

// holdOrder is called as the pointer moves over the list: it keeps the order
// on screen, and lets it go once the pointer has rested for holdRest.
func (a *App) holdOrder(c *ui.Context, shown []sideItem) {
	if a.hold.held.Peek() == nil {
		h := &heldOrder{clock: map[string]time.Time{}}
		for _, it := range shown {
			if it.kind == itemRow && it.pinned {
				h.pinned = append(h.pinned, it.row.ID)
			}
		}
		for _, s := range a.sessions.Peek() {
			h.clock[s.ID] = s.UpdatedAt
		}
		a.hold.held.Set(h)
	}
	a.hold.cancel()
	a.hold.cancel = c.After(holdRest, a.releaseOrder)
}

// releaseOrder lets the list take the order its conversations now have.
func (a *App) releaseOrder() {
	a.hold.cancel()
	a.hold.cancel = func() {}
	a.hold.held.Set(nil)
}

// isPinned reports whether the person pinned a conversation.
func (a *App) isPinned(id string) bool {
	_, ok := a.prefs.Peek().Pinned[id]
	return ok
}

// setPin pins a conversation to the group at the top, or sends it back to
// its place. Nothing else about the conversation changes. The open
// conversation is never out of sight, so the group it lands in unfolds.
// Deleting a conversation ends its pin; a pin whose conversation the Daemon
// does not list is kept, since the Daemon lists the newest ones alone.
func (a *App) setPin(id string, on bool) {
	p := a.prefs.Peek()
	if _, was := p.Pinned[id]; was == on {
		return
	}
	pinned := maps.Clone(p.Pinned)
	if pinned == nil {
		pinned = map[string]time.Time{}
	}
	if on {
		pinned[id] = a.cfg.Now()
	} else {
		delete(pinned, id)
	}
	p.Pinned = pinned
	a.setPrefs(p)
	if a.selected.Peek() == id {
		a.reveal(id)
	}
}

// togglePinned folds the group of the pinned conversations, or unfolds it.
func (a *App) togglePinned() {
	p := a.prefs.Peek()
	p.PinnedFolded = !p.PinnedFolded
	a.setPrefs(p)
}

// reveal unfolds what hides a conversation in the list as it is grouped:
// Pinned for a pinned one, and for any other its folder or its day.
func (a *App) reveal(id string) {
	s, ok := a.session(id)
	if !ok {
		return
	}
	p := a.prefs.Peek()
	if open := p.unfolded(s, a.cfg.Home, a.cfg.Now()); !samePlaces(p, open) {
		a.setPrefs(open)
	}
}

// unfolded is the Prefs with the group open that holds a Session, as the
// list is grouped.
func (p Prefs) unfolded(s contract.SessionInfo, home string, now time.Time) Prefs {
	if _, pinned := p.Pinned[s.ID]; pinned {
		p.PinnedFolded = false
		return p
	}
	switch viewGroup.value(p) {
	case groupFolder:
		if dir := folderOf(s, home); slices.Contains(p.Folded, dir) {
			p.Folded = toggled(p.Folded, dir)
		}
	case groupDate:
		if at := dayBucket(p.listedAt(s), now); dayFolded(p.Days, at) {
			p.Days = daysWith(p.Days, dayIDs[at], false)
		}
	}
	return p
}

// listedAt is the time the list places a Session by, among the days: when it
// was made while the list is sorted so, else when it last changed.
func (p Prefs) listedAt(s contract.SessionInfo) time.Time {
	if viewSort.value(p) == sortCreated {
		return createdOf(s)
	}
	return s.UpdatedAt
}

// daysWith is days with the date group id folded or not. It leaves days as
// it is.
func daysWith(days map[string]bool, id string, folded bool) map[string]bool {
	out := maps.Clone(days)
	if out == nil {
		out = map[string]bool{}
	}
	out[id] = folded
	return out
}

// samePlaces reports whether two Prefs fold the same groups.
func samePlaces(a, b Prefs) bool {
	return a.PinnedFolded == b.PinnedFolded && slices.Equal(a.Folded, b.Folded) && maps.Equal(a.Days, b.Days)
}

// toggleDay folds a date group, or unfolds it.
func (a *App) toggleDay(id string) {
	at := slices.Index(dayIDs[:], id)
	if at < 0 {
		return
	}
	p := a.prefs.Peek()
	p.Days = daysWith(p.Days, id, !dayFolded(p.Days, at))
	a.setPrefs(p)
}

// foldHead builds the header of a group that is the window's own, Pinned or
// a day: a button that folds and unfolds it, with svg before its name when
// it has one. Folded, it shows a chevron and what goes on in the group.
func (a *App) foldHead(it sideItem, top float32, svg *ui.SVG, toggle func()) {
	label := "Fold " + it.name
	if it.folded {
		label = "Unfold " + it.name
	}
	head := ui.ButtonBase().Key(it.key).Label(label).
		Style(style.Height(headHeight), style.Margin(top, 0, 0, 0), style.Padding(0, rowPad), style.Radius(radiusControl), style.NoShrink(true),
			style.TextColor(a.look.muted), ground)
	if it.folded {
		head.Tooltip(it.tally.words())
	}
	head.Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Gap(headGap)).Children(func() {
			if svg != nil {
				ui.Icon(svg).Style(style.Width(headIcon), style.Height(headIcon), style.NoShrink(true))
			}
			a.headName(it.name)
			if !it.folded {
				return
			}
			ui.Icon(iconRight).Style(style.Width(chevronSize), style.Height(chevronSize), style.NoShrink(true))
			ui.Spacer()
			a.foldedEnd(it)
		})
	})
	head.OnClick(toggle)
}
