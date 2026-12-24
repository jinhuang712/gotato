package window

import (
	"fmt"
	"math"
	"sort"
	"time"
)

// The parts of the session's end that the Speed view offers.
const (
	speedShort  = time.Minute
	speedMiddle = 5 * time.Minute
	speedLong   = 10 * time.Minute
)

// speedPresets are the choices of the time window: the last of the session, or
// all of it.
var speedPresets = []speedWindow{{last: speedShort}, {last: speedMiddle}, {last: speedLong}, {}}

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

// short names a choice of the window, "5m".
func (w speedWindow) short() string {
	if w.last == 0 {
		return "All"
	}
	return fmt.Sprintf("%dm", int(w.last.Minutes()))
}

// label names the window on its button.
func (w speedWindow) label(now clock) string {
	switch {
	case w.dragged():
		return now.span(w.custom)
	case w.last > 0:
		return fmt.Sprintf("Last %d min", int(w.last.Minutes()))
	}
	return "All replies"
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

// metricText writes a measure with the digits its chart needs.
func metricText(m speedMetric, v float64) string {
	switch {
	case math.IsNaN(v):
		return notKnown
	case m == speedDelay:
		return decimal(v, 2)
	case rounded(v, 1) >= wholeThousands:
		return thousands(int(math.Round(v)))
	}
	return decimal(v, 1)
}
