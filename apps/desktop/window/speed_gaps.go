package window

import (
	"github.com/egoist/mygo/ui"

	s "github.com/egoist/mygo/style"
)

// The sizes of the list of the compaction gaps, in points.
const (
	gapRowTall  = 32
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
	a := v.a
	ui.Show(func() bool { return v.shown.Get().timed }, func() {
		ui.ButtonBase().Key("gap-button").Label("Compaction gaps").Expanded(v.gaps.Get).
			Style(s.Height(trendFigureHead), s.Padding(0, gapTight), s.Margin(0, -gapTight), s.Radius(radiusPick), s.Gap(gapTight), ground).
			OnClick(func() { v.gaps.Set(!v.gaps.Peek()) }).
			Children(func() {
				a.trendFigureName(iconCompaction, "Compaction gaps")
				a.openChevron(v.gaps)
			})
	}, func() { a.trendFigureName(iconCompaction, "Compaction gaps") })
}

// openChevron builds the mark of a button that opens a panel: it points down
// while the panel is closed and up while it is open.
func (a *App) openChevron(open *ui.Signal[bool]) {
	ui.Show(open.Get, func() { a.mark(iconFold, a.look.text2, trendFigureIcon) }, func() { a.mark(iconDown, a.look.text2, trendFigureIcon) })
}

// gapList builds the list of the gaps in the window under the charts, and
// scrolls to it.
func (v *speedView) gapList(charts ui.Element) {
	list := ui.Column().Key("gap-list").Style(inspectionColumn, s.MaxWidth(contextMaxWidth), s.Padding(0, contextPad, contextPad, contextPad), s.NoShrink(true)).Children(func() {
		v.a.block().Style(s.Padding(speedNotePad)).Children(func() {
			ui.Row().Style(s.Margin(0, 0, gapLoose, 0)).Children(func() {
				ui.Text("Between replies").Style(s.FontSize(sizeCaption), s.FontWeight(weightBold))
				ui.Spacer()
				v.a.textButton("gap-back", "Back to charts", nil, nil).Style(s.FontSize(sizeCaption), s.Margin(0, -padControl, 0, 0)).OnClick(func() { v.gaps.Set(false) })
			})
			ui.DynamicOn(v.shown.Get, func(shown *speedShown) { v.gapRows(shown, charts) })
		})
	})
	list.ScrollIntoView(ui.ScrollIntoViewOptions{})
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
			v.cursor.Set(speedCursor{speedPick{pickGap, shown.gapFirst + i}, true})
			charts.ScrollIntoView(ui.ScrollIntoViewOptions{Align: s.Start})
		})
	}
}

// gapRow builds the row of one gap: when it was, a bar as long as its share of
// the longest one, and how long it was.
func (v *speedView) gapRow(shown *speedShown, g speedGap, share float32) ui.Element {
	a := v.a
	inside := timeRange{shown.clamped(g.start), shown.clamped(g.end)}
	clocks := clocksText(inside, a.zone())
	return ui.ButtonBase().Key(g.after).Label("Gap "+clocks).Style(s.Height(gapRowTall), s.Padding(0, gapTight), s.Margin(0, -gapTight), s.Radius(radiusPick), s.Gap(gapRowApart), ground).Children(func() {
		a.figures(clocks, a.look.text2)
		ui.Box().Style(s.Grow(1), s.MinWidth(0), s.Height(gapBarTall), s.Radius(gapBarTall/2), s.Background(a.look.fill2)).Children(func() {
			ui.Box().Style(s.Width(s.Percent(100*share)), s.Height(gapBarTall), s.Radius(gapBarTall/2), s.Background(a.look.muted))
		})
		a.figures(gapText(shown.inside(g)), a.look.text).Style(s.MinWidth(gapLengthW), s.TextAlign(s.End), s.FontWeight(weightMedium))
	})
}
