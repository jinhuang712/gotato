package window

import (
	"image"
	"testing"

	"github.com/egoist/mygo/ui"
)

// costSnapHeight is that of the picture of the prototype.
const costSnapHeight = 1100

// TestSnapshotCost draws the expanded Cost view of the prototype's record in each
// of its states.
func TestSnapshotCost(t *testing.T) {
	click := func(names ...string) func(*cardRig) {
		return func(r *cardRig) {
			for _, name := range names {
				r.click(name)
			}
		}
	}
	on := func(i, n int) func(*cardRig) {
		return func(r *cardRig) { r.tt.MoveTo(r.costPoint("Per request chart", i, n)) }
	}
	none := func(*cardRig) {}
	compacted := compactedRecord()
	for _, c := range []struct {
		name   string
		steps  []costStep
		width  int
		height int
		set    func(*cardRig)
	}{
		{"latest", costRecord, speedSnapWidth, costSnapHeight, none},
		{"cursor", costRecord, speedSnapWidth, costSnapHeight, on(20, 24)},
		{"row-open", costRecord, speedSnapWidth, costSnapHeight, click("Peak request")},
		{"tools-open", costRecord, speedSnapWidth, costSnapHeight, click("Tool results")},
		{"by-cost", costRecord, speedSnapWidth, costSnapHeight, click("Newest first")},
		{"compaction", compacted, speedSnapWidth, costSnapHeight, on(19, 26)},
		{"no-rates", costRecord, speedSnapWidth, costSnapHeight, none},
		{"empty", nil, speedSnapWidth, costSnapHeight, none},
		{"notes", costRecord, speedSnapWidth, costSnapHeight, click("How it’s measured")},
		{"narrow", costRecord, speedSnapNarrow, costSnapHeight, none},
		{"narrow-cursor", costRecord, speedSnapNarrow, costSnapHeight, on(10, 24)},
		{"narrow-row", costRecord, speedSnapNarrow, costSnapHeight, click("Peak request")},
		{"middle", costRecord, 1040, costSnapHeight, on(10, 24)},
		{"one-request", costRecord[:1], speedSnapWidth, costSnapHeight, none},
		{"many", manyCosts(2000), speedSnapWidth, costSnapHeight, none},
		{"many-peak", manyCosts(2000), speedSnapWidth, costSnapHeight, click("Peak request")},
		{"long", manyCosts(67), speedSnapWidth, costSnapHeight, on(23, 67)},
		{"low", costRecord, speedSnapWidth, 480, click("Peak request")},
	} {
		a, _ := costViewApp(t, c.steps)
		if c.name == "no-rates" {
			noRates(a)
		}
		view := func() {
			a.panes.showInspection(inspectionTarget{card: cardCost})
			a.View()
		}
		snapEach(t, "cost-"+c.name, image.Pt(c.width, c.height), view, func(tt *ui.Tester) {
			settle(tt)
			c.set(&cardRig{t, a, tt})
			settle(tt)
		})
	}
}
