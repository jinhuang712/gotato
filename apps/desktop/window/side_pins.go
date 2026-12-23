package window

import (
	"maps"
	"slices"
	"strings"
	"time"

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

// pinRank is where its state puts a pinned card.
func pinRank(state cardState) int {
	return slices.Index(urgency[:], state)
}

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

// isPinned reports whether the person pinned a conversation.
func (a *App) isPinned(id string) bool {
	_, ok := a.prefs.Peek().Pinned[id]
	return ok
}

// pin pins a conversation to the group at the top.
func (a *App) pin(id string) {
	if !a.isPinned(id) {
		a.pinnedWith(id, func(pinned map[string]time.Time) { pinned[id] = a.now() })
	}
}

// unpin sends a conversation back to its place. Deleting one ends its pin; a pin
// whose conversation the Daemon does not list is kept, since the Daemon lists
// the newest ones alone.
func (a *App) unpin(id string) {
	if a.isPinned(id) {
		a.pinnedWith(id, func(pinned map[string]time.Time) { delete(pinned, id) })
	}
}

// pinnedWith changes the pins by edit, which moves the conversation id and
// nothing else about it. The open conversation is never out of sight, so the
// group it lands in unfolds.
func (a *App) pinnedWith(id string, edit func(pinned map[string]time.Time)) {
	p := a.prefs.Peek()
	pinned := maps.Clone(p.Pinned)
	if pinned == nil {
		pinned = map[string]time.Time{}
	}
	edit(pinned)
	p.Pinned = pinned
	a.prefs.keep(p)
	if a.convs.selected.Peek() == id {
		a.reveal(id)
	}
}

// togglePinned folds the group of the pinned conversations, or unfolds it.
func (a *App) togglePinned() {
	p := a.prefs.Peek()
	p.PinnedFolded = !p.PinnedFolded
	a.prefs.keep(p)
}

// stateSince is when a Session's card last changed what it says: when its
// last Run ended, else when the conversation last changed.
func stateSince(s contract.SessionInfo) time.Time {
	if !s.Running && s.Last != nil && !s.Last.EndedAt.IsZero() {
		return s.Last.EndedAt
	}
	return s.UpdatedAt
}
