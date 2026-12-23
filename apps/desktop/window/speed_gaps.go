package window

import (
	"github.com/egoist/mygo/ui"

	s "github.com/egoist/mygo/style"
)

// The sizes of the list of the compaction gaps, in points.
const (
	gapBarTall  = 4
	gapRowApart = 15
	gapLengthW  = 54
)

// pausedText is the time of the gaps, as the figure under the charts adds it to
// their count.
func (s *speedShown) pausedText() string {
	if s.paused == 0 {
		return ""
	}
	return "· " + gapText(s.paused)
}

// gapButton builds the name of the figure of the gaps, which opens their list.
// Gaps with no times have no list.
func (v *speedView) gapButton() {
	const name = "Compaction gaps"
	ui.Show(func() bool { return v.shown.Get().timed },
		func() { v.a.trendFigureButton(iconCompaction, name, v.gaps) },
		func() { v.a.trendFigureName(iconCompaction, name) })
}

// gapList builds the list of the gaps in the window.
func (v *speedView) gapList(charts ui.Element) {
	v.a.trendList("Between replies", v.gaps, func() {
		ui.DynamicOn(v.shown.Get, func(shown *speedShown) { v.gapRows(shown, charts) })
	})
}

func (v *speedView) gapRows(shown *speedShown, charts ui.Element) {
	if len(shown.pauses()) == 0 {
		v.a.label("No compaction gaps in this range.")
		return
	}
	longest := shown.inside(shown.pauses()[0])
	for _, g := range shown.pauses() {
		longest = max(longest, shown.inside(g))
	}
	for i, g := range shown.pauses() {
		share := float32(1)
		if longest > 0 {
			share = float32(shown.inside(g)) / float32(longest)
		}
		v.gapRow(shown, g, share).OnClick(func() {
			v.gaps.Set(false)
			v.period.Set(false)
			v.axis.Set(axisTime)
			v.cursor.pin(speedPick{pickGap, shown.gapFirst + i})
			charts.ScrollIntoView(ui.ScrollIntoViewOptions{Align: s.Start})
		})
	}
}

// gapRow builds the row of one gap: when it was, a bar as long as its share of
// the longest one, and how long it was.
func (v *speedView) gapRow(shown *speedShown, g speedGap, share float32) ui.Element {
	a := v.a
	inside := timeRange{shown.clamped(g.start), shown.clamped(g.end)}
	clocks := clocksText(inside, a.now.zone())
	return ui.ButtonBase().Key(g.after).Label("Gap "+clocks).Style(trendRow, s.Gap(gapRowApart)).Children(func() {
		a.figures(clocks, a.look.text2)
		ui.Box().Style(s.Grow(1), s.MinWidth(0), s.Height(gapBarTall), s.Radius(gapBarTall/2), s.Background(a.look.fill2)).Children(func() {
			ui.Box().Style(s.Width(s.Percent(percent*share)), s.Height(gapBarTall), s.Radius(gapBarTall/2), s.Background(a.look.muted))
		})
		a.figures(gapText(shown.inside(g)), a.look.text).Style(s.MinWidth(gapLengthW), s.TextAlign(s.End), s.FontWeight(weightMedium))
	})
}
