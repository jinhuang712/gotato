package window

import (
	"image"
	"testing"

	"github.com/egoist/mygo/ui"
)

// The sizes the Speed view is drawn at.
const (
	speedSnapWidth  = 1480
	speedSnapHeight = 900
	speedSnapNarrow = 480
)

// TestSnapshotSpeed draws the expanded Speed view of the prototype's record in
// each of its states.
func TestSnapshotSpeed(t *testing.T) {
	click := func(names ...string) func(*cardRig) {
		return func(r *cardRig) {
			for _, name := range names {
				r.click(name)
			}
		}
	}
	for _, c := range []struct {
		name  string
		width int
		set   func(*cardRig)
	}{
		{"latest", speedSnapWidth, func(*cardRig) {}},
		{"cursor", speedSnapWidth, func(r *cardRig) { r.tt.MoveTo(r.sample(speedRate, 22)) }},
		{"time-gap", speedSnapWidth, func(r *cardRig) {
			r.click("By time")
			r.tt.MoveTo(r.gapPoint(11))
		}},
		{"window", speedSnapWidth, click("Time window: Full session")},
		{"range", speedSnapWidth, func(r *cardRig) {
			r.click("Time window: Full session")
			r.tt.Drag(r.track(0.3), r.track(0.6))
		}},
		{"gaps", speedSnapWidth, click("Compaction gaps")},
		{"empty", speedSnapWidth, func(r *cardRig) {
			r.click("Time window: Full session")
			r.tt.Drag(r.track(0.83), r.track(0.89))
		}},
		{"notes", speedSnapWidth, click("How it’s measured")},
		{"narrow", speedSnapNarrow, func(*cardRig) {}},
		{"narrow-gap", speedSnapNarrow, func(r *cardRig) {
			r.click("By time")
			r.tt.MoveTo(r.gapPoint(11))
		}},
		{"narrow-window", speedSnapNarrow, click("Time window: Full session")},
	} {
		a, _ := usageAppWith(t, speedEvents(speedRecord))
		view := func() {
			a.openInspection(inspectionTarget{card: cardSpeed})
			a.View()
		}
		snapEach(t, "speed-"+c.name, image.Pt(c.width, speedSnapHeight), view, func(tt *ui.Tester) {
			settle(tt)
			c.set(&cardRig{t, a, tt})
			settle(tt)
		})
	}
}
