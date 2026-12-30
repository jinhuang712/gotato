package window

import (
	"time"

	"github.com/jinhuang712/gotato/core/ref"
	"github.com/jinhuang712/gotato/models"

	"github.com/jinhuang712/gotato/harness/contract"
)

// nativeMotions are the motions of the built-in tools that toolKinds has no words
// for. Their names already describe the action.
var nativeMotions = map[string]*markMotion{
	contract.ToolSpawn:   {2800 * time.Millisecond, true, poseSpawn},
	contract.ToolSend:    {2600 * time.Millisecond, true, poseSend},
	contract.ToolPeek:    {2850 * time.Millisecond, true, posePeek},
	contract.ToolControl: {3000 * time.Millisecond, true, poseControl},
	models.PickToolName:  {2650 * time.Millisecond, true, posePick},
	ref.ReadResult:       {2950 * time.Millisecond, true, poseReadResult},
	ref.ReadSegment:      {3100 * time.Millisecond, true, poseReadSegment},
}

// poseSpawn parts the two columns outward and lights the right one, as the
// session that starts beside this one.
func poseSpawn(t float64, q *squares) {
	u := pulse(t, 0.05, 0.3, 0.68, 0.94)
	q.size(3.6, u)
	for i := range q {
		q[i].shift(2+10*float64(i%2), 4.5+5*float64(i/2), u)
	}
	q[1].glow(u)
	q[3].glow(u)
}

// poseSend sweeps the two columns to the right together, while the light passes
// from the one behind to the one ahead, as a message does.
func poseSend(t float64, q *squares) {
	u, sweep := pulse(t, 0.04, 0.22, 0.74, 0.96), ease(t, 0.26, 0.6)
	q.size(3.2, u)
	for i := range q {
		lit := sweep
		if i%2 == 0 {
			lit = 1 - sweep
		}
		q[i].shift(2.2+4.2*float64(i%2)+5.4*sweep, 4.9+4.2*float64(i/2), u)
		q[i].glow(u * lit)
	}
}

// posePeek lifts the top pair off the bottom one, as a lid, and lights one of
// the pair after the other.
func posePeek(t float64, q *squares) {
	u := pulse(t, 0.05, 0.24, 0.76, 0.95)
	for i := range 2 {
		at := 0.22 + 0.24*float64(i)
		q[i].side -= 0.7 * u
		q[i].y -= 1.65 * u
		q[i].glow(pulse(t, at, at+0.15, at+0.19, at+0.34))
		q[i+2].ink -= 0.27 * u
	}
}

// poseControl closes the gap between the top and the bottom of each column, which
// makes the two bars of a pause.
func poseControl(t float64, q *squares) {
	u := pulse(t, 0.06, 0.28, 0.7, 0.94)
	q.size(3.8, u)
	for i := range q {
		q[i].shift(q[i].x, 4.8+4.4*float64(i/2), u)
		q[i].glow(u)
	}
}

// posePick grows one square and shrinks the others around it.
func posePick(t float64, q *squares) {
	u := pulse(t, 0.06, 0.3, 0.66, 0.92)
	q.size(3, u)
	q[0].side += 3.4 * u
	for i := range q {
		q[i].shift(4.8+6.1*float64(i%2), 4.8+6.1*float64(i/2), u)
	}
	q[0].glow(u)
}

// poseReadResult draws the bottom pair up to the top one, as a page pulled back
// out of a file.
func poseReadResult(t float64, q *squares) {
	u, drawn := pulse(t, 0.04, 0.22, 0.76, 0.96), ease(t, 0.28, 0.58)
	q.size(3.5, u)
	for i := range 2 {
		x := 4.6 + 4.8*float64(i)
		q[i].shift(x, 3.2, u)
		q[i].ink -= 0.27 * u
		q[i+2].shift(x, 11.9-4.4*drawn, u)
		q[i+2].glow(u)
	}
}

// poseReadSegment slides the two rows past each other, there and back, and lights
// the two squares that meet in the middle.
func poseReadSegment(t float64, q *squares) {
	u := pulse(t, 0.05, 0.27, 0.73, 0.95)
	slide := pulse(t, 0.05, 0.27, 0.36, 0.64) - pulse(t, 0.36, 0.64, 0.73, 0.95)
	q.size(3.5, u)
	for i := range q {
		way, lit := 1.0, slide
		if i > 1 {
			way = -1
		}
		if i == 1 || i == 2 {
			lit = -slide
		}
		q[i].shift(4.5+5*float64(i%2)+2.5*way*slide, 4.5+5*float64(i/2), u)
		q[i].glow(max(0, lit))
	}
}
