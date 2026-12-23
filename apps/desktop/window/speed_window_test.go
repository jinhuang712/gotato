package window

import (
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/timeline"
)

// Last N minutes count back from the end of the last reply, and never start
// before the first one.
func TestSpeedWindowPresets(t *testing.T) {
	series := recordSeries(t)
	last := series.samples[66].end
	five := series.within(speedWindow{last: 5 * time.Minute})
	if !five.to.Equal(last) || !five.from.Equal(last.Add(-5*time.Minute)) {
		t.Errorf("the last 5 minutes run from %v to %v", five.from, five.to)
	}
	for _, r := range five.replies() {
		if r.at.Before(five.from) {
			t.Errorf("reply %d started before the window", r.turn.Number)
		}
	}
	all := series.within(speedWindow{last: time.Hour})
	if !all.from.Equal(speedStart) || len(all.replies()) != 67 {
		t.Errorf("an hour starts at %v with %d replies", all.from, len(all.replies()))
	}
}

// The full session grows as replies come, and a custom range stays.
func TestSpeedWindowAsRepliesCome(t *testing.T) {
	turns := []timeline.TurnUsage{speedTurn(1, 0, 5, 1, 50), speedTurn(2, 60, 5, 1, 50)}
	custom := speedWindow{custom: timeRange{speedStart.Add(30 * time.Second), speedStart.Add(65 * time.Second)}}
	more := speedSeriesOf(append(turns, speedTurn(3, 120, 5, 1, 50)))
	if n := len(more.within(speedWindow{}).replies()); n != 3 {
		t.Errorf("the full session holds %d replies", n)
	}
	if shown := more.within(custom); len(shown.replies()) != 1 || !shown.from.Equal(custom.custom.from) || !shown.to.Equal(custom.custom.to) {
		t.Errorf("the custom range moved to %v – %v with %d replies", shown.from, shown.to, len(shown.replies()))
	}
}

// A window that cuts a gap counts the part inside it.
func TestSpeedWindowCutsAGap(t *testing.T) {
	compacted := speedTurn(2, 60, 5, 1, 50)
	compacted.Compacted = true
	series := speedSeriesOf([]timeline.TurnUsage{speedTurn(1, 0, 5, 1, 50), compacted})
	inside := series.within(speedWindow{custom: timeRange{speedStart.Add(20 * time.Second), speedStart.Add(50 * time.Second)}})
	if len(inside.replies()) != 0 || len(inside.pauses()) != 1 || inside.paused != 30*time.Second {
		t.Errorf("%d replies, gaps of %v", len(inside.replies()), inside.paused)
	}
	if got := inside.emptyReason(); got != "The selected time falls within a compaction gap." {
		t.Errorf("reason %q", got)
	}
}

func TestSpeedWindowLabels(t *testing.T) {
	lo, hi := speedStart, speedStart.Add(3*time.Minute)
	for _, c := range []struct {
		window speedWindow
		want   string
	}{
		{speedWindow{}, "All replies"}, {speedWindow{last: 5 * time.Minute}, "Last 5 min"},
		{speedWindow{custom: timeRange{lo, hi}}, "07:06:16 – 07:09:16"},
		{speedWindow{custom: timeRange{lo, hi.Add(24 * time.Hour)}}, "Dec 14, 07:06 – Dec 15, 07:09"},
	} {
		if got := c.window.label(time.UTC); got != c.want {
			t.Errorf("label %q, want %q", got, c.want)
		}
	}
	if got := datesText(timeRange{lo, hi}); got != "Dec 14, 2026" {
		t.Errorf("date %q", got)
	}
	if got := datesText(timeRange{lo, hi.Add(24 * time.Hour)}); got != "Dec 14 – Dec 15, 2026" {
		t.Errorf("dates %q", got)
	}
}

// The person selects a range on the track, moves it and drags its handles. It
// stays inside the session and keeps its least length.
func TestRangeDrags(t *testing.T) {
	at := func(s float64) time.Time { return speedStart.Add(time.Duration(s * float64(time.Second))) }
	session := timeRange{at(0), at(600)}
	for name, c := range map[string]struct {
		part     rangePart
		from, to float64
		want     timeRange
	}{
		"select back":          {rangeNew, 300, 100, timeRange{at(100), at(300)}},
		"select too short":     {rangeNew, 300, 310, timeRange{at(200), at(400)}},
		"move":                 {rangeWhole, 300, 350, timeRange{at(250), at(450)}},
		"move past the end":    {rangeWhole, 300, 900, timeRange{at(400), at(600)}},
		"start":                {rangeStart, 200, 100, timeRange{at(100), at(400)}},
		"start past the end":   {rangeStart, 200, 500, timeRange{at(370), at(400)}},
		"end":                  {rangeEnd, 400, 500, timeRange{at(200), at(500)}},
		"end before the start": {rangeEnd, 400, 0, timeRange{at(200), at(230)}},
	} {
		drag := rangeDrag{part: c.part, at: at(c.from), held: timeRange{at(200), at(400)}, session: session}
		if got := drag.to(at(c.to)); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}
