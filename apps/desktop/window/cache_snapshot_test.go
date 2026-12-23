package window

import (
	"image"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/jinhuang712/gotato/models"
)

// TestSnapshotCache draws the expanded Cache view of the prototype's record in
// each of its states.
func TestSnapshotCache(t *testing.T) {
	click := func(names ...string) func(*cardRig) {
		return func(r *cardRig) {
			for _, name := range names {
				r.click(name)
			}
		}
	}
	on := func(i int) func(*cardRig) {
		return func(r *cardRig) { r.tt.MoveTo(r.cachePoint("Hit rate chart", i, 67)) }
	}
	none := func(*cardRig) {}
	record, written := recordInputs(), writtenInputs()
	for _, c := range []struct {
		name   string
		inputs []models.Usage
		width  int
		set    func(*cardRig)
	}{
		{"latest", record, speedSnapWidth, none},
		{"cursor", record, speedSnapWidth, on(22)},
		{"pinned-miss", record, speedSnapWidth, click("Cache misses", "Miss 07:14:36")},
		{"misses", record, speedSnapWidth, click("Cache misses")},
		{"range-menu", record, speedSnapWidth, click("Range: All 67 replies")},
		{"range", record, speedSnapWidth, click("Range: All 67 replies", "Last 12 replies")},
		{"writes", written, speedSnapWidth, none},
		{"writes-cursor", written, speedSnapWidth, on(41)},
		{"empty", []models.Usage{{InputTokens: 1000}}, speedSnapWidth, none},
		{"notes", record, speedSnapWidth, click("How it’s measured")},
		{"narrow", record, speedSnapNarrow, none},
		{"narrow-writes", written, speedSnapNarrow, on(41)},
		{"narrow-misses", record, speedSnapNarrow, click("Cache misses")},
	} {
		a, _ := cacheApp(t, c.inputs)
		view := func() {
			a.panes.openInspection(inspectionTarget{card: cardCache})
			a.View()
		}
		snapEach(t, "cache-"+c.name, image.Pt(c.width, speedSnapHeight), view, func(tt *ui.Tester) {
			settle(tt)
			c.set(&cardRig{t, a, tt})
			settle(tt)
		})
	}
}
