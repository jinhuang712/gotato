package window

import (
	"cmp"
	"fmt"
	"time"
)

// This file writes times as the person reads them: how long something took, how
// long ago it was, and when. The methods of clock write when, in the window's
// zone, whatever zone a time comes in.

// The lengths a duration is counted in.
const (
	day  = 24 * time.Hour
	week = 7 * day
)

// inUnits writes a duration in two units: 2m 05s.
func inUnits(d, large, small time.Duration, names string) string {
	return fmt.Sprintf("%d%c %02d%c", d/large, names[0], d%large/small, names[1])
}

// seconds writes a duration as the person reads it: 4s, 12s, 2m 05s, 3h 05m,
// 11d 21h. Under a second it writes nothing, because a time that short tells
// the person nothing. It counts the seconds that passed, as a clock does.
func seconds(d time.Duration) string {
	switch {
	case d < time.Second:
		return ""
	case d < time.Minute:
		return fmt.Sprintf("%ds", d/time.Second)
	case d < time.Hour:
		return inUnits(d, time.Minute, time.Second, "ms")
	case d < day:
		return inUnits(d, time.Hour, time.Minute, "hm")
	default:
		return inUnits(d, day, time.Hour, "dh")
	}
}

// took writes how long a task ran, and "0s" under a second.
func took(d time.Duration) string { return cmp.Or(seconds(d), "0s") }

// gapText writes how long a compaction gap lasts, to the nearest second.
func gapText(d time.Duration) string { return cmp.Or(seconds(d.Round(time.Second)), "<1s") }

// latency writes how long an answer took to come: 340 ms, 1.6s, 1m 15s. Unlike
// seconds it writes a time under one second, since a request whose prompt was
// read from the cache answers that fast. Under a millisecond it writes nothing,
// as a time that short is not a measure.
func latency(d time.Duration) string {
	const tenth = time.Second / 10
	switch {
	case d < time.Millisecond:
		return ""
	case d.Round(time.Millisecond) < time.Second:
		return fmt.Sprintf("%d ms", d.Round(time.Millisecond)/time.Millisecond)
	case d.Round(tenth) < time.Minute:
		return decimal(d.Seconds(), 1) + "s"
	}
	return seconds(d.Round(time.Second))
}

// briefLatency is latency in tenths of a second alone, and in whole seconds from
// ten on, for a small card: 0.6s, 1.2s, 72s.
func briefLatency(d time.Duration) string {
	const tenth, wholes = time.Second / 10, 10 * time.Second
	switch {
	case latency(d) == "":
		return ""
	case d.Round(tenth) < wholes:
		return decimal(max(d, tenth).Seconds(), 1) + "s"
	}
	return grouped(int(d.Round(time.Second)/time.Second)) + "s"
}

// remaining writes what is left of a time that ends within the given minute, the
// first being the last one: <1m, 42m, 1h, 1h 05m.
func remaining(minutes int) string {
	d := time.Duration(minutes) * time.Minute
	switch {
	case minutes <= 1:
		return "<1m"
	case d < time.Hour:
		return fmt.Sprintf("%dm", minutes)
	case d%time.Hour == 0:
		return fmt.Sprintf("%dh", d/time.Hour)
	}
	return inUnits(d, time.Hour, time.Minute, "hm")
}

// age writes how long ago something happened in a few characters: now, 12m,
// 2h, 3d, 5w.
func age(d time.Duration) string {
	if d < time.Minute {
		return "now"
	}
	unit, suffix := ageUnit(d)
	return fmt.Sprintf("%d%s", d/unit, suffix)
}

// ageUnit chooses the unit for a short relative age.
func ageUnit(d time.Duration) (time.Duration, string) {
	switch {
	case d < time.Hour:
		return time.Minute, "m"
	case d < day:
		return time.Hour, "h"
	case d < week:
		return day, "d"
	default:
		return week, "w"
	}
}

// The layouts of a time and of a day.
const (
	secondLayout = "15:04:05"
	minuteLayout = "15:04"
	dayLayout    = "Jan 2"
	yearLayout   = "Jan 2, 2006"
)

// spanDash stands between the two ends of a range.
const spanDash = " – "

func (now clock) write(at time.Time, layout string) string { return at.In(now.zone()).Format(layout) }

// second is a time to the second, 15:04:05, and minute one to the minute, 15:04.
func (now clock) second(at time.Time) string { return now.write(at, secondLayout) }
func (now clock) minute(at time.Time) string { return now.write(at, minuteLayout) }

// date is the calendar day of a time, which tells two days apart.
func (now clock) date(at time.Time) string { return now.write(at, time.DateOnly) }

// oneDay reports whether a range starts and ends on one day.
func (now clock) oneDay(r timeRange) bool { return now.date(r.from) == now.date(r.to) }

// calendar is the day of a time, with the year when it is not the present one.
func (now clock) calendar(at time.Time) string {
	if at.In(now.zone()).Year() != now().Year() {
		return now.write(at, yearLayout)
	}
	return now.write(at, dayLayout)
}

// day names the day of a time as seen from now: Today, Yesterday, or its date.
func (now clock) day(at time.Time) string {
	switch ago := daysAgo(at, now()); {
	case ago <= 0:
		return dayRows[dayToday].name
	case ago == 1:
		return dayRows[dayYesterday].name
	}
	return now.calendar(at)
}

// moment is when a message came: the minute today, and with its date before.
func (now clock) moment(at time.Time) string {
	if now.date(at) == now.date(now()) {
		return now.minute(at)
	}
	return now.calendar(at) + ", " + now.minute(at)
}

// within is when something of a range happened: to the second, or with its day
// when the range goes over more than one.
func (now clock) within(at time.Time, r timeRange) string {
	switch {
	case at.IsZero():
		return notKnown
	case now.oneDay(r):
		return now.second(at)
	}
	return now.dayMinute(at)
}

func (now clock) dayMinute(at time.Time) string {
	return now.write(at, dayLayout) + ", " + now.minute(at)
}

// seconds is when a range starts and ends to the second, without its days.
func (now clock) seconds(r timeRange) string { return now.second(r.from) + spanDash + now.second(r.to) }

// span is when a range starts and ends, with the days when it goes over more
// than one.
func (now clock) span(r timeRange) string {
	if now.oneDay(r) {
		return now.seconds(r)
	}
	return now.dayMinute(r.from) + spanDash + now.dayMinute(r.to)
}

// minutes is span to the minute, and one time for a range within a minute.
func (now clock) minutes(r timeRange) string {
	switch {
	case !now.oneDay(r):
		return now.span(r)
	case now.minute(r.from) == now.minute(r.to):
		return now.minute(r.from)
	}
	return now.minute(r.from) + spanDash + now.minute(r.to)
}

// days is the day of a range, or its first and last.
func (now clock) days(r timeRange) string {
	last := now.write(r.to, yearLayout)
	if now.oneDay(r) {
		return last
	}
	return now.write(r.from, dayLayout) + spanDash + last
}
