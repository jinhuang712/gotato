package window

import (
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/timeline"
)

// Both axes break the curve at every gap of the record: with a slit by reply,
// and over the real width of the gap by time.
func TestSpeedPlotBreaksAtGaps(t *testing.T) {
	even, timed := plotted(t, speedWindow{}, axisReply), plotted(t, speedWindow{}, axisTime)
	if n := len(even.curve[speedRate].slits); n != 12 || len(even.curve[speedRate].ys) != 67 {
		t.Errorf("by reply the curve has %d slits", n)
	}
	breaks := 0
	for _, y := range timed.curve[speedDelay].ys {
		if math.IsNaN(float64(y)) {
			breaks++
		}
	}
	if breaks != 12 {
		t.Errorf("by time the curve breaks %d times", breaks)
	}
	from, to := timed.span(11)
	if want := timed.gaps[11].end.Sub(timed.gaps[11].start).Seconds() / timed.length().Seconds(); math.Abs(float64(to-from)-want) > 1e-4 {
		t.Errorf("the last gap takes %v of the axis, want %v", to-from, want)
	}
}

// Replies stand the same way apart by reply, and at their start by time.
func TestSpeedPlotSpacesReplies(t *testing.T) {
	turns := []timeline.TurnUsage{speedTurn(1, 0, 5, 1, 50), speedTurn(2, 10, 5, 0, 50), speedTurn(3, 80, 20, 1, 50)}
	shown := speedSeriesOf(turns).within(speedWindow{})
	for axis, want := range [][]float32{{0, 0.5, 1}, {0, 0.1, 0.8}} {
		plot := newSpeedPlot(shown, axis)
		for i, x := range plot.xs {
			if math.Abs(float64(x-want[i])) > 1e-6 {
				t.Errorf("axis %d puts reply %d at %v, want %v", axis, i+1, x, want[i])
			}
		}
		if !plot.curve[speedDelay].alone(0) || !plot.curve[speedDelay].alone(2) || plot.curve[speedDelay].alone(1) || plot.curve[speedRate].alone(1) {
			t.Errorf("axis %d does not leave a break at the reply with no first token", axis)
		}
	}
}

// The reply numbers of the axis are round, and keep off its ends.
func TestSpeedReplyTicks(t *testing.T) {
	plot := plotted(t, speedWindow{}, axisReply)
	var got []string
	for _, tick := range plot.labels(850, time.UTC) {
		got = append(got, tick.Label)
	}
	if want := "[1 10 20 30 40 50 60 67]"; fmt.Sprint(got) != want {
		t.Errorf("ticks %v, want %s", got, want)
	}
	many := newSpeedPlot(speedSeriesOf(nil).within(speedWindow{}), axisReply)
	if ticks := many.labels(850, time.UTC); len(ticks) != 0 {
		t.Errorf("no replies have the ticks %v", ticks)
	}
	if got := replySpacing(0.85, replyRoom); got != 100 {
		t.Errorf("a thousand replies are numbered every %d", got)
	}
}

// Clock times are round, have seconds only where one needs them, and name the
// day at midnight.
func TestSpeedClockTicks(t *testing.T) {
	midnight := time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		from  time.Time
		long  time.Duration
		first string
	}{{speedStart, time.Minute, "07:06:20"}, {speedStart, 16 * time.Minute, "07:07"}, {midnight.Add(-time.Minute), 12 * time.Hour, "Dec 15"}} {
		ticks := clockTicks(timeRange{c.from, c.from.Add(c.long)}, 850, time.UTC)
		if len(ticks) < 2 || len(ticks) > 850/clockRoom+6 || ticks[0].Label != c.first {
			t.Errorf("%v from %v is labeled %v", c.long, c.from, ticks)
		}
		seen := map[string]bool{}
		for _, tick := range ticks {
			if seen[tick.Label] {
				t.Errorf("%q stands twice on the axis of %v", tick.Label, c.long)
			}
			seen[tick.Label] = true
		}
	}
}
