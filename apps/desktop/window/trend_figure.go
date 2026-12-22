package window

import (
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The sizes of a figure under a chart, in points.
const (
	trendFigureSize = 19
	trendFigureIcon = 14
	trendFigureHead = 20
	trendTrack      = -0.4
	// groupDigits is how many digits stand between two commas.
	groupDigits = 3
)

// trendFigures builds the figures under the charts in one row, or in pairs. Each
// takes the style build is given.
func trendFigures(l trendLayout, build func(each s.Attr)) {
	row := ui.Row().Key("figures").Style(s.Align(s.Start), s.Justify(s.SpaceBetween), s.NoShrink(true), s.Margin(trendFiguresOver, 0, 0, 0))
	each := s.Of()
	if l.paired {
		row.Style(s.Wrap(true), s.GapY(trendRowGap))
		each = s.Width(s.Percent(100 / 2))
	}
	row.Children(func() { build(each) })
}

// trendFigure builds one figure under a chart: head builds its name, and under
// it stand the value and its unit.
func (a *App) trendFigure(head func(), value, unit func() string) ui.Element {
	return ui.Column().Style(s.NoShrink(true), s.MinWidth(0)).Children(func() {
		ui.Row().Style(s.Height(trendFigureHead)).Children(head)
		ui.Row().Style(s.Align(s.Baseline), s.Gap(gapTight-2)).Children(func() {
			ui.Text(value).Style(s.FontSize(trendFigureSize), s.FontWeight(weightMedium), s.LetterSpacing(trendTrack), s.FontFeatures("tnum"), s.SingleLine(true))
			a.figuresOf(unit, a.look.text2)
		})
	})
}

// trendFigureName builds the name of a figure after its icon.
func (a *App) trendFigureName(mark *ui.SVG, name string) {
	ui.Row().Style(s.Gap(gapTight)).Children(func() {
		a.mark(mark, a.look.text2, trendFigureIcon)
		a.figures(name, a.look.text2)
	})
}

// trendDot builds the round mark of a part of a chart in its color.
func trendDot(ink s.Color) {
	ui.Box().Style(s.Width(swatchSize), s.Height(swatchSize), s.Radius(swatchSize/2), s.NoShrink(true), s.Background(ink))
}

// trendFigureButton builds the name of a figure as the button that opens its
// list.
func (a *App) trendFigureButton(mark *ui.SVG, name string, open *ui.Signal[bool]) {
	ui.ButtonBase().Key(name).Label(name).Expanded(open.Get).
		Style(s.Height(trendFigureHead), s.Padding(0, gapTight), s.Margin(0, -gapTight), s.Radius(radiusPick), s.Gap(gapTight), ground).
		OnClick(func() { open.Set(!open.Peek()) }).
		Children(func() {
			a.trendFigureName(mark, name)
			a.openChevron(open)
		})
}

// grouped writes a count with a comma between its thousands: 52,927.
func grouped(n int) string {
	text := strconv.Itoa(n)
	for i := len(text) - groupDigits; i > 0; i -= groupDigits {
		text = text[:i] + "," + text[i:]
	}
	return text
}
