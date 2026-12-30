package window

import (
	"slices"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
)

// dayGroup is a date group of the list, from the newest day to the oldest.
type dayGroup int

const (
	dayToday dayGroup = iota
	dayYesterday
	dayWeek
	dayMonth
	dayOlder
	dayGroups
)

// dayRows are the header of each date group, and its name in Prefs.Days.
var dayRows = [dayGroups]struct{ name, id string }{
	dayToday:     {"Today", "today"},
	dayYesterday: {"Yesterday", "yesterday"},
	dayWeek:      {"Last 7 days", "week"},
	dayMonth:     {"Last 30 days", "month"},
	dayOlder:     {"Older", "older"},
}

// daysOpen is how many of the date groups are open until the person folds
// one: today and yesterday. An older one is one line of what goes on in it.
const daysOpen = 2

// dayFolded reports whether the group of a day is folded: as the person left it,
// else when it is older than yesterday, in the list of all, and none of its rows
// is open or runs. One that is open stays so while the pointer holds the list.
func (l listing) dayFolded(day dayGroup, rows []contract.SessionInfo) bool {
	if folded, ok := l.prefs.Days[dayRows[day].id]; ok {
		return folded
	}
	return day >= daysOpen && viewShow.value(l.prefs) == showAll && (l.hold == nil || !l.hold.open[day]) &&
		!slices.ContainsFunc(rows, func(s contract.SessionInfo) bool { return atWork(s) || s.ID == l.keep })
}

// The days that the two longer groups and the filters reach back.
const (
	weekDays  = 7
	monthDays = 30
)

// dayGroupOf is the group of the day t falls on, as seen from now: days are the
// calendar's, in the local time of now.
func dayGroupOf(t, now time.Time) dayGroup {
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
	var groups [dayGroups][]contract.SessionInfo
	for _, s := range list {
		day := dayGroupOf(l.prefs.listedAt(s, l.at(s)), l.now)
		groups[day] = append(groups[day], s)
	}
	var items []sideItem
	for i, rows := range groups {
		if len(rows) == 0 {
			continue
		}
		day := dayGroup(i)
		head := sideItem{kind: itemDay, key: "day:" + dayRows[day].id, name: dayRows[day].name, day: day}
		if l.dayFolded(day, rows) {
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
// next displayed date change, the next result that is new no more, and when the
// view counts days, midnight. It is false when the list waits for nothing.
func nextChange(sessions []contract.SessionInfo, now time.Time, p Prefs) (time.Duration, bool) {
	wait, ok := nextDateChange(sessions, now, p.sideDetails())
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
