package window

import (
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
)

// The date groups, by their index in dayNames and dayIDs.
const (
	dayToday = iota
	dayYesterday
	dayWeek
	dayMonth
	dayOlder
)

// The headers of the date groups, from the newest day to the oldest, and
// how many days back each reaches.
var dayNames = [...]string{"Today", "Yesterday", "Last 7 days", "Last 30 days", "Older"}

// dayIDs name the date groups in Prefs.Days, in the order of dayNames.
var dayIDs = [...]string{"today", "yesterday", "week", "month", "older"}

// daysOpen is how many of the date groups are open until the person folds
// one: today and yesterday. An older one is one line of what goes on in it.
const daysOpen = 2

// dayFolded reports whether the date group at a place among dayNames is
// folded: as the person left it, else when it is older than yesterday.
func dayFolded(days map[string]bool, at int) bool {
	if folded, ok := days[dayIDs[at]]; ok {
		return folded
	}
	return at >= daysOpen
}

// The days that the two longer groups and the filters reach back.
const (
	weekDays  = 7
	monthDays = 30
)

// dayBucket is the index in dayNames of the group of the day t falls on, as
// seen from now: days are the calendar's, in the local time of now.
func dayBucket(t, now time.Time) int {
	switch d := daysAgo(t, now); {
	case d <= 0:
		return dayToday
	case d == 1:
		return dayYesterday
	case d <= weekDays:
		return dayWeek
	case d <= monthDays:
		return dayMonth
	}
	return dayOlder
}

// daysAgo counts the calendar days from the day t falls on to the day of
// now, both in the zone of now. It counts dates, not hours, so that a day
// of 23 or 25 hours at a change of summer time is one day.
func daysAgo(t, now time.Time) int {
	y, m, d := t.In(now.Location()).Date()
	ny, nm, nd := now.Date()
	from := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	to := time.Date(ny, nm, nd, 0, 0, 0, 0, time.UTC)
	return int(to.Sub(from) / day)
}

// byDay makes one group of each day header that holds a conversation, the
// newest day first. Within a group the Sessions keep the order of the sort,
// and a folded group is its header alone.
func (l listing) byDay(list []contract.SessionInfo) []sideItem {
	var buckets [len(dayNames)][]contract.SessionInfo
	for _, s := range list {
		stamp := l.at(s)
		if l.sort == sortCreated {
			stamp = createdOf(s)
		}
		b := dayBucket(stamp, l.now)
		buckets[b] = append(buckets[b], s)
	}
	var items []sideItem
	for b, rows := range buckets {
		if len(rows) == 0 {
			continue
		}
		head := sideItem{kind: itemDay, key: "day:" + dayNames[b], name: dayNames[b], day: dayIDs[b]}
		if dayFolded(l.days, b) {
			head.folded, head.tally = true, l.tallyOf(rows)
			items = append(items, head)
			continue
		}
		items = append(items, head)
		items = append(items, l.twoLines(rows)...)
	}
	return items
}

// untilMidnight is how long until the day of now ends, in its zone.
func untilMidnight(now time.Time) time.Duration {
	y, m, d := now.Date()
	return time.Date(y, m, d+1, 0, 0, 0, 0, now.Location()).Sub(now)
}

// byDate says the view shows something that depends on the day: the date
// groups, or a filter that counts days.
func byDate(p Prefs) bool {
	show := viewShow.value(p)
	return viewGroup.value(p) == groupDate || show == showWeek || show == showMonth
}

// nextChange is how long until the sidebar's list changes by itself: the
// next age under an hour, the next result that is new no more, and when the
// view counts days, midnight. It is false when the list waits for nothing.
func nextChange(sessions []contract.SessionInfo, now time.Time, p Prefs) (time.Duration, bool) {
	wait, ok := nextAge(sessions, now)
	if old, some := p.untilOld(sessions, now); some && (!ok || old < wait) {
		wait, ok = old, true
	}
	if byDate(p) {
		if m := untilMidnight(now); !ok || m < wait {
			wait, ok = m, true
		}
	}
	return wait, ok
}
