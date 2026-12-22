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

// grouped writes a count with a comma between its thousands: 52,927.
func grouped(n int) string {
	text := strconv.Itoa(n)
	for i := len(text) - groupDigits; i > 0; i -= groupDigits {
		text = text[:i] + "," + text[i:]
	}
	return text
}
