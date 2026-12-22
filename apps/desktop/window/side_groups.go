package window

import (
	"slices"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
)

// listing is how the sidebar arranges the conversations: the choices of the
// panel, and what the arrangement needs to know besides.
type listing struct {
	group, sort, show string
	// keep is the open conversation, which the filter never hides.
	keep string
	now  time.Time
	home string
	// folded holds the folders whose group is folded.
	folded map[string]bool
	// order are the folders the person put in an order of their own.
	order []string
	// seen says which results the person looked at.
	seen Prefs
	// spaces are the named Workspaces, whose groups come before the folders'.
	spaces []contract.WorkspaceInfo
	// days says which date groups the person folded or unfolded, by ID; any
	// other is folded when it is older than yesterday.
	days map[string]bool
	// pinned is when the person pinned each conversation of the group at the
	// top, and pinnedFolded whether that group is folded.
	pinned       map[string]time.Time
	pinnedFolded bool
	// hold is the order the list keeps while the pointer moves over it, or
	// nil.
	hold *heldOrder
}

// arrange makes the lines of the sidebar's list of the Sessions: those the
// filter lets through, grouped and ordered as the listing says, and at the
// end the line of how many the filter hid. An empty list has no lines.
func arrange(all []contract.SessionInfo, l listing) []sideItem {
	pins, rest := l.split(all)
	kept, hidden := l.filter(rest)
	slices.SortStableFunc(kept, l.compare)
	items := l.pinnedLines(pins)
	switch l.group {
	case groupFolder:
		items = append(items, l.byFolder(kept)...)
	case groupDate:
		items = append(items, l.byDay(kept)...)
	default:
		items = append(items, l.twoLines(kept)...)
	}
	if len(items) > 0 {
		items[0].first = true
	}
	if hidden > 0 {
		items = append(items, sideItem{kind: itemMore, key: "more", count: hidden})
	}
	return items
}

// filter splits the Sessions into those the listing shows, in a list of its
// own, and the number it hides. The open conversation and a running one are
// shown whatever the filter says.
func (l listing) filter(all []contract.SessionInfo) (kept []contract.SessionInfo, hidden int) {
	for _, s := range all {
		if l.admits(s) {
			kept = append(kept, s)
		} else {
			hidden++
		}
	}
	return kept, hidden
}

// admits reports whether the filter shows s: by the day of its last
// activity, counted as the date headers count it.
func (l listing) admits(s contract.SessionInfo) bool {
	if s.Running || s.ID == l.keep {
		return true
	}
	switch l.show {
	case showRunning:
		return false
	case showWeek:
		return daysAgo(s.UpdatedAt, l.now) <= weekDays
	case showMonth:
		return daysAgo(s.UpdatedAt, l.now) <= monthDays
	}
	return true
}

// at is when a Session last changed, as the list orders by it: the time held
// while the pointer moves over the list, else the Session's own.
func (l listing) at(s contract.SessionInfo) time.Time {
	if l.hold != nil {
		if at, ok := l.hold.clock[s.ID]; ok {
			return at
		}
	}
	return s.UpdatedAt
}

// compare orders two Sessions as the listing sorts them: the most recent
// activity first, the newest first, or by title, and the most recent
// activity first among equals.
func (l listing) compare(a, b contract.SessionInfo) int {
	switch l.sort {
	case sortCreated:
		if c := createdOf(b).Compare(createdOf(a)); c != 0 {
			return c
		}
	case sortName:
		if c := strings.Compare(strings.ToLower(titleOf(a)), strings.ToLower(titleOf(b))); c != 0 {
			return c
		}
	}
	return l.at(b).Compare(l.at(a))
}
