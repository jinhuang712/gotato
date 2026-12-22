package window

import (
	"math"
	"slices"
	"strconv"
	"time"

	"github.com/egoist/mygo/ui/chart"
)

// The least room between two labels of the shared axis, in points: between
// numbers of replies in a wide and in a narrow chart, and between clock times
// without and with seconds. endRoom is what a number keeps from the first and
// the last one.
const (
	replyRoom  = 80
	replyThin  = 57
	clockRoom  = 72
	secondRoom = 90
	endRoom    = 42
	// clockFine is the longest window whose labels have room for seconds.
	clockFine = 5 * time.Minute
)

// labels are the ticks of the shared axis for a chart of the given width.
func (p *speedPlot) labels(width float32, zone *time.Location) []chart.Tick {
	if p.byTime {
		return clockTicks(p.timeRange, width, zone)
	}
	return p.replyTicks(width)
}

// replyTicks number the first and the last reply, and round numbers between.
func (p *speedPlot) replyTicks(width float32) []chart.Tick {
	n := len(p.xs)
	if n == 0 {
		return nil
	}
	room := float32(replyRoom)
	if width < speedNarrow {
		room = replyThin
	}
	every := replySpacing(width/float32(max(n-1, 1)), room)
	var out []chart.Tick
	for i, r := range p.replies() {
		x := p.xs[i] * width
		inner := r.turn.Number%every == 0 && x > endRoom && width-x > endRoom
		if i == 0 || i == n-1 || inner {
			out = append(out, chart.Tick{At: p.xs[i], Label: strconv.Itoa(r.turn.Number)})
		}
	}
	return out
}

// replySpacing is the least of 1, 2, 5, 10, 20, 50 and so on that sets numbers
// room apart, with step points between two replies.
func replySpacing(step, room float32) int {
	for tens := 1; ; tens *= 10 {
		for _, round := range []int{1, 2, 5} {
			if step*float32(round*tens) >= room {
				return round * tens
			}
		}
	}
}

// clockTicks are round clock times, with seconds where one needs them, and the
// day at midnight.
func clockTicks(r timeRange, width float32, zone *time.Location) []chart.Tick {
	room := float32(clockRoom)
	if r.length() <= clockFine {
		room = secondRoom
	}
	scale := chart.NewTime(r.from.In(zone), r.to.In(zone))
	ticks := scale.Ticks(max(2, int(width/room)))
	at := func(t chart.Tick) time.Time { return time.UnixMilli(int64(math.Round(t.Value))).In(zone) }
	layout := "15:04"
	if slices.ContainsFunc(ticks, func(t chart.Tick) bool { return at(t).Second() != 0 }) {
		layout = clockLayout
	}
	for i, t := range ticks {
		ticks[i].Label = at(t).Format(layout)
		if h, m, s := at(t).Clock(); h+m+s == 0 {
			ticks[i].Label = at(t).Format(dayLayout)
		}
	}
	return ticks
}
