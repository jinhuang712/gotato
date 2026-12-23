package window

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"time"
)

// speedPresets are the choices of the time window: the last of the session, or
// all of it.
var speedPresets = []struct {
	name   string
	window speedWindow
}{
	{"1m", speedWindow{last: time.Minute}}, {"5m", speedWindow{last: 5 * time.Minute}},
	{"10m", speedWindow{last: 10 * time.Minute}}, {"All", speedWindow{}},
}

// speedWindow is the part of the session the Speed view shows: the range the
// person dragged, the last of it, or, when zero, all of it.
type speedWindow struct {
	last   time.Duration
	custom timeRange
}

// dragged reports whether the window is a range of the person's own.
func (w speedWindow) dragged() bool { return w.custom != timeRange{} }

// in is the time the window covers of a session.
func (w speedWindow) in(session timeRange) timeRange {
	switch {
	case w.dragged():
		return w.custom
	case w.last > 0:
		return timeRange{session.clamped(session.to.Add(-w.last)), session.to}
	}
	return session
}

// label names the window on its button.
func (w speedWindow) label(zone *time.Location) string {
	switch {
	case w.dragged():
		return clocksText(w.custom, zone)
	case w.last > 0:
		return fmt.Sprintf("Last %d min", int(w.last.Minutes()))
	}
	return "All replies"
}

const (
	clockLayout = "15:04:05"
	dayLayout   = "Jan 2"
	// minuteLayout is a time without its seconds, and dayMinuteLayout one with
	// its day.
	minuteLayout    = "15:04"
	dayMinuteLayout = dayLayout + ", " + minuteLayout
)

func sameDay(x, y time.Time) bool { return x.Format(time.DateOnly) == y.Format(time.DateOnly) }

// clockWithin writes the time at, with its day when first and last are on two.
func clockWithin(at, first, last time.Time, zone *time.Location) string {
	switch {
	case at.IsZero():
		return notKnown
	case sameDay(first.In(zone), last.In(zone)):
		return at.In(zone).Format(clockLayout)
	}
	return at.In(zone).Format(dayMinuteLayout)
}

// clocksText writes when a range starts and ends, with the days when it spans
// more than one.
func clocksText(r timeRange, zone *time.Location) string {
	from, to := r.from.In(zone), r.to.In(zone)
	if sameDay(from, to) {
		return r.clocks(zone)
	}
	return from.Format(dayMinuteLayout) + " – " + to.Format(dayMinuteLayout)
}

// in is the range in another time zone.
func (r timeRange) in(zone *time.Location) timeRange {
	return timeRange{r.from.In(zone), r.to.In(zone)}
}

// clocks writes when the range starts and ends without its days.
func (r timeRange) clocks(zone *time.Location) string {
	return r.from.In(zone).Format(clockLayout) + " – " + r.to.In(zone).Format(clockLayout)
}

// datesText writes the day of a range, or its first and last.
func datesText(r timeRange) string {
	last := r.to.Format(dayLayout + ", 2006")
	if sameDay(r.from, r.to) {
		return last
	}
	return r.from.Format(dayLayout) + " – " + last
}

// speedShown is what a window holds of a series: the replies that started in
// it, the gaps that reach into it, and their figures.
type speedShown struct {
	*speedSeries
	timeRange
	speedFigures

	// first and past bound the replies, gapFirst and gapPast the gaps, by index.
	first, past, gapFirst, gapPast int
}

func (s *speedShown) replies() []speedSample { return s.samples[s.first:s.past] }
func (s *speedShown) pauses() []speedGap     { return s.gaps[s.gapFirst:s.gapPast] }

// within is the part of the series a window holds. A series with no time axis
// has no window, and is whole.
func (s *speedSeries) within(w speedWindow) *speedShown {
	shown := &speedShown{speedSeries: s, past: len(s.samples), gapPast: len(s.gaps)}
	if s.timed {
		shown.timeRange = w.in(s.session())
		shown.cut()
	}
	shown.speedFigures = speedFiguresOf(shown.replies())
	for _, g := range shown.pauses() {
		shown.paused += shown.inside(g)
	}
	return shown
}

func (s *speedShown) cut() {
	s.first = sort.Search(len(s.samples), func(i int) bool { return !s.samples[i].at.Before(s.from) })
	s.past = sort.Search(len(s.samples), func(i int) bool { return s.samples[i].at.After(s.to) })
	s.gapFirst = sort.Search(len(s.gaps), func(i int) bool { return s.gaps[i].end.After(s.from) })
	s.gapPast = max(s.gapFirst, sort.Search(len(s.gaps), func(i int) bool { return !s.gaps[i].start.Before(s.to) }))
}

// inside is how long a gap lasts inside the window, 0 when its times are not
// known.
func (s *speedShown) inside(g speedGap) time.Duration {
	if !s.timed {
		return 0
	}
	return timeRange{g.start, g.end}.shared(s.timeRange)
}

// emptyReason says why no reply started in the window.
func (s *speedShown) emptyReason() string {
	for _, g := range s.pauses() {
		if !s.from.Before(g.start) && !s.to.After(g.end) {
			return "The selected time falls within a compaction gap."
		}
	}
	return "Choose a wider time window."
}

// notKnown stands for a measure that is not known.
const notKnown = "—"

// metricText writes a measure with the digits its chart needs.
func metricText(m speedMetric, v float64) string {
	switch {
	case math.IsNaN(v):
		return notKnown
	case m == speedDelay:
		return strconv.FormatFloat(v, 'f', 2, 64)
	case v >= wholeThousands:
		return thousands(int(v))
	}
	return strconv.FormatFloat(v, 'f', 1, 64)
}

// gapText writes how long a compaction gap lasts.
func gapText(d time.Duration) string {
	if d < time.Second/2 {
		return "<1s"
	}
	return seconds(d.Round(time.Second))
}
