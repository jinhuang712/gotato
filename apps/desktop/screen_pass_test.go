package desktop_test

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// How the log of the window tells a frame, and what the test reports of them.
const (
	// screenStamp is how a build with the e2e tag stamps a line of its log.
	screenStamp = "2006/01/02 15:04:05.000000"
	// screenNotShown is what a frame's line says when no screen showed it.
	screenNotShown = "not shown"
	// The two percentiles the test reports.
	screenMedian = 0.5
	screenP95    = 0.95
)

// screenFrame is one frame of the window, as its log tells it.
type screenFrame struct {
	// at is when the frame ended.
	at time.Time
	// took is the whole frame in milliseconds, and present the part of it
	// that handed it to the screen, which may wait for the next refresh.
	took, present float64
	// shown is false when no screen showed the frame.
	shown bool
}

// screenFrameLine reads a line of MYGO_FRAME_STATS in a build with the e2e
// tag: its stamp, what the frame took, its present and how it was drawn.
var screenFrameLine = regexp.MustCompile(`^(\S+ \S+) mygo: frame \d+ took ([0-9.]+) ms: .* present ([0-9.]+) \((.*)\), other `)

// frameOf reads a frame from a line of the window's log.
func frameOf(line string) (screenFrame, bool) {
	m := screenFrameLine.FindStringSubmatch(line)
	if m == nil {
		return screenFrame{}, false
	}
	at, err := time.ParseInLocation(screenStamp, m[1], time.Local)
	if err != nil {
		return screenFrame{}, false
	}
	took, _ := strconv.ParseFloat(m[2], 64)
	present, _ := strconv.ParseFloat(m[3], 64)
	return screenFrame{at: at, took: took, present: present, shown: !strings.HasPrefix(m[4], screenNotShown)}, true
}

// percentile is the sample at the share p of them, by the nearest rank.
func percentile(samples []float64, p float64) float64 {
	s := slices.Clone(samples)
	slices.Sort(s)
	return s[max(int(math.Ceil(p*float64(len(s))))-1, 0)]
}

// screenPass is what the frames of one pass tell.
type screenPass struct {
	frames int
	// The time from the end of a frame to the end of the next, and the work
	// of a frame before its present, each at the median and at the 95th
	// percentile, in milliseconds.
	interval50, interval95, work50, work95 float64
}

// passOf reads a pass from its frames, and fails the test when a screen did
// not show them.
func passOf(t *testing.T, name string, frames []screenFrame) screenPass {
	t.Helper()
	if len(frames) < 2 {
		t.Fatalf("the %s pass drew %d frames", name, len(frames))
	}
	var intervals, work []float64
	hidden := 0
	for i, f := range frames {
		if !f.shown {
			hidden++
		}
		work = append(work, f.took-f.present)
		if i > 0 {
			intervals = append(intervals, float64(f.at.Sub(frames[i-1].at))/float64(time.Millisecond))
		}
	}
	if hidden > 0 {
		t.Fatalf("no screen showed %d of the %d frames of the %s pass: unlock the screen and leave the window uncovered", hidden, len(frames), name)
	}
	return screenPass{
		frames:     len(frames),
		interval50: percentile(intervals, screenMedian), interval95: percentile(intervals, screenP95),
		work50: percentile(work, screenMedian), work95: percentile(work, screenP95),
	}
}

// measures are the measures of a pass, under the ID and the name of its
// goal.
func (p screenPass) measures(id, name, how string) []measure {
	how = fmt.Sprintf("the real window on a lit screen, a build with the e2e tag, MYGO_FRAME_STATS=all; %s; %d frames", how, p.frames)
	return []measure{
		{ID: id + "_interval_p95", Name: name + ": frame interval, 95th percentile", Value: p.interval95, Unit: "ms",
			How: how + "; the time from the end of a frame to the end of the next"},
		{ID: id + "_interval_p50", Name: name + ": frame interval, median", Value: p.interval50, Unit: "ms", How: how},
		{ID: id + "_work_p95", Name: name + ": work of a frame, 95th percentile", Value: p.work95, Unit: "ms",
			How: how + "; what a frame took less its present, which may wait for the screen's refresh"},
		{ID: id + "_work_p50", Name: name + ": work of a frame, median", Value: p.work50, Unit: "ms", How: how},
	}
}
