package window

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
)

// listing is how the sidebar arranges the conversations: the person's choices,
// and what the arrangement needs to know besides.
type listing struct {
	// prefs hold the choices of the panel, the pins, the folds and the results
	// looked at. The order of the folders in them is the one a drag shows, while
	// it shows one.
	prefs Prefs
	// places are the named Workspaces, whose groups come before the folders', and
	// what the folders are called.
	places places
	now    time.Time
	// keep is the open conversation, which the filter never hides and whose day is
	// not folded by itself.
	keep string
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
	l.sort(kept)
	items := l.pinnedLines(pins)
	switch viewGroup.value(l.prefs) {
	case groupFolder:
		items = append(items, l.byFolder(kept)...)
	case groupDate:
		items = append(items, l.byDay(kept)...)
	default:
		items = append(items, l.twoLines(kept)...)
	}
	if len(items) > 0 && items[0].kind != itemRow {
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
	show := viewShow.value(l.prefs)
	for _, s := range all {
		if s.Running || s.ID == l.keep || l.within(show, s) {
			kept = append(kept, s)
		} else {
			hidden++
		}
	}
	return kept, hidden
}

// within reports whether the value show of the filter lets s through: by the day
// of its last activity, counted as the date headers count it.
func (l listing) within(show string, s contract.SessionInfo) bool {
	switch show {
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

// sort orders the Sessions as the person chose: the most recent activity first,
// the newest first, or by title, and the most recent activity first among equals.
func (l listing) sort(list []contract.SessionInfo) {
	by := viewSort.value(l.prefs)
	slices.SortStableFunc(list, func(a, b contract.SessionInfo) int {
		c := 0
		switch by {
		case sortCreated:
			c = createdOf(b).Compare(createdOf(a))
		case sortName:
			c = strings.Compare(strings.ToLower(titleOf(a)), strings.ToLower(titleOf(b)))
		}
		return cmp.Or(c, l.at(b).Compare(l.at(a)))
	})
}
