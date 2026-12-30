package window

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// The curves are drawn through the last Turns, one line for each kind of input,
// and the pointer on a Turn says its true shares, since the smoothing of a dip
// makes it shallower than it was.
func TestThePointerOnTheCurvesSaysTheTrueShares(t *testing.T) {
	c := newQuiet(t)
	c.putCard(cardCache, placeSidebar, cardLarge)
	curve := c.app.usage.curve.Peek()
	if len(curve) != len(usageTurns) {
		t.Fatalf("the curves hold %d Turns, want %d", len(curve), len(usageTurns))
	}
	chart := c.mustFind("Cache curves")
	step := (chart.W - 2*curveEdge) / float32(len(curve)-1)
	for _, turn := range []int{4, 7} {
		c.tt.MoveTo(ui.Point{X: chart.X + curveEdge + float32(turn)*step, Y: chart.Y + chart.H/2})
		c.tt.Advance(time.Second)
		want := curveTip(curve, turn)
		for _, v := range want.values {
			if !c.shows(v.name) || !c.shows(v.value) {
				t.Errorf("the pointer on Turn %d: the window shows %q, want %q", turn+1, c.tt.Texts(), want)
			}
		}
	}
	if want := "Cache hit 0%\nCache write 97%\nNot cached 3%"; curveTip(curve, 0).String() != want {
		t.Errorf("the first Turn says %q, want %q", curveTip(curve, 0), want)
	}
}

// The curves draw again only as the shares change, which a minute of the
// countdown does not and a new request does.
func TestTheCurvesFollowTheSharesAlone(t *testing.T) {
	a, cv, tail := usageStaged(t)
	c := quietOf(t, a, 18*time.Minute)
	c.putCard(cardCache, placeSidebar, cardLarge)
	changes := 0
	c.tt = ui.NewTester(func() {
		a.View()
		ui.WatchFunc(a.usage.curve.Get, func(_, _ []tokenCounts) { changes++ }, slices.Equal)
	}, snapWidth+overviewWidth, snapHeight)
	settle(c.tt)
	before, ends := changes, c.app.usage.ends.Peek().words()
	for range 2 {
		c.clock += time.Minute
		c.moved()
	}
	if changes != before || c.app.usage.ends.Peek().words() == ends {
		t.Errorf("the curves changed %d times over two minutes, and the card says %q after %q", changes-before, c.app.usage.ends.Peek().words(), ends)
	}
	state := cv.live.Peek()
	for _, e := range tail {
		state.Apply(e)
	}
	cv.live.Notify()
	settle(c.tt)
	if changes != before+1 || len(a.usage.curve.Peek()) != len(usageTurns) {
		t.Errorf("a new request changed the curves %d times, to %d Turns", changes-before, len(a.usage.curve.Peek()))
	}
}

// One Turn alone draws level lines, and the line through Turns never goes past
// them.
func TestTheLineThroughTurns(t *testing.T) {
	if got := curvePath([]float32{10}, 0, 100).Bounds(); got.H != 0 || got.W != 100 {
		t.Errorf("one Turn draws %v, want a level line 100 wide", got)
	}
	ys := smoothed([]float32{40, 10, 10, 40, 5})
	if len(ys) != 4*curvePer+1 {
		t.Fatalf("%d points, want %d", len(ys), 4*curvePer+1)
	}
	for k, y := range ys {
		if y < 5-0.001 || y > 40+0.001 {
			t.Errorf("point %d is at %v, past the Turns' 5 to 40", k, y)
		}
	}
	if turnAt(0, 100, 5) != 0 || turnAt(100, 100, 5) != 4 || turnAt(50, 100, 5) != 2 || turnAt(30, 100, 1) != 0 || turnAt(30, 100, 0) != -1 {
		t.Error("the Turn under the pointer is not the nearest")
	}
}
