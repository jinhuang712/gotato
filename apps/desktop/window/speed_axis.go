package window

import (
	"math"
	"slices"
	"time"

	"github.com/egoist/mygo/ui/chart"
)

// The least room between two clock times on the shared axis, in points, without
// and with seconds.
const (
	clockRoom  = 72
	secondRoom = 90
	// clockFine is the longest window whose labels have room for seconds.
	clockFine = 5 * time.Minute
)

// labels are the ticks of the shared axis for a chart of the given width.
func (p *speedPlot) labels(width float32, zone *time.Location) []chart.Tick {
	if p.byTime {
		return clockTicks(p.timeRange, width, zone)
	}
	return replyTicks(p.xs, func(i int) int { return p.replies()[i].turn.Number }, width)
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
	layout := minuteLayout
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
