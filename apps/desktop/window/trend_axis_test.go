package window

import (
	"testing"

	s "github.com/egoist/mygo/style"
)

// A label of the axis stays inside the chart however long it is: one with
// seconds or a day is wider than one of minutes.
func TestTheLastLabelStaysInsideTheChart(t *testing.T) {
	const edge = 400
	for _, label := range []string{"7", "15:04", "15:04:05", "Dec 14"} {
		wide := textWidth(label, trendLabelSize)
		for x := float32(edge - 60); x <= edge; x++ {
			at, align := axisSpot(x, wide, edge)
			end := at
			if align == s.Center {
				end += wide / 2
			}
			if end > edge {
				t.Errorf("%q at %v reaches %v, past the edge at %v", label, x, end, float32(edge))
			}
			if x+wide/2 <= edge && (at != x || align != s.Center) {
				t.Errorf("%q at %v has room and is not centered", label, x)
			}
		}
	}
}
