package window

import (
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// What the large card says of the last miss is never cut, in the sidebar and in
// the columns over the composer, whatever the reason is.
func TestTheLastMissIsNeverCut(t *testing.T) {
	for _, why := range []string{whyNone, whyModel, whyCompact, whyIdle, whySetup, whyUnknown} {
		for _, g := range []grid{gridOf(0), gridOf(tableThree)} {
			a := sampleApp()
			rows := []tableRow{{mark: a.glyph(cacheFactMarks[1]), name: "Last miss", value: why}}
			// The column is all the room the card has in the sidebar, and a
			// third of it over the composer.
			wide := float32(overviewWidth - 2*overviewPad - 2 - 2*cardPadX)
			if g.columns > 1 {
				wide = (inside(columnWidth) - 2*fileApart) / tableColumns
			}
			tt := ui.NewTester(func() {
				ui.Column().Label("column").Style(s.Width(wide), s.NoShrink(true)).Children(func() { a.table(g.column().look(rows), 0, rows) })
			}, 700, 100)
			settle(tt)
			column, name, value := findIn(t, tt, "column"), findIn(t, tt, "Last miss"), findIn(t, tt, why)
			if name.W < textWidth("Last miss", g.size)-1 || value.W < textWidth(why, g.size)-1 || value.X+value.W > column.X+column.W+1 {
				t.Errorf("%q in %v points: the name is %v wide, the value %v wide at %v in %v", why, wide, name.W, value.W, value.X, column)
			}
		}
	}
}

// findIn is where a window shows a text.
func findIn(t *testing.T, tt *ui.Tester, text string) ui.Rect {
	t.Helper()
	box, ok := tt.Find(text)
	if !ok {
		t.Fatalf("%q does not show: %q", text, tt.Texts())
	}
	return box
}
