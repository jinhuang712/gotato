package window

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// trendReference is a level line over a chart, such as an average: its name and
// the dashes it is drawn in.
type trendReference struct {
	name string
	// on and off are the lengths of a dash and of the room after it, and ink
	// how strong the line is over the chart.
	on, off, ink float32
}

var (
	averageLine = trendReference{"Average", 5, 5, 0.6}
	medianLine  = trendReference{"Median", 0.1, 3.2, 0.9}
)

// The sizes of a reference line and of the button that shows it, in points.
const (
	referenceStroke = 1.05
	sampleStroke    = 1.4
	referenceSample = 19
	referenceTall   = 10
	referenceLeast  = 33
	// referenceOff is how much of a button shows while its line does not.
	referenceOff = 0.55
)

// paint draws the line across the box r at the height y.
func (l trendReference) paint(p *ui.Painter, r ui.Rect, y, width float32, ink s.Color) {
	path := (&ui.Path{}).MoveTo(r.X, y).LineTo(r.X+r.W, y).Cap(ui.RoundCap).Dash(0, l.on, l.off)
	p.StrokePath(path, width, ink)
}

// referenceToggle builds the button that shows and hides a reference line, with
// a sample of the line, its name and its value.
func (v *speedView) referenceToggle(l trendReference, chart string, on *ui.Signal[bool], value func() string) {
	a := v.a
	name := l.name + " " + chart
	ui.ToggleBase(on).Key(name).Label(name).
		Style(s.Height(controlHeight), s.Padding(0, gapTight), s.Radius(radiusPick), s.Gap(gapTight), s.NoShrink(true), ground, trendOff(on)).
		Children(func() {
			ui.Box().Style(s.Width(referenceSample), s.Height(referenceTall)).Draw(func(p *ui.Painter, r ui.Rect) {
				l.paint(p, ui.Rect{X: r.X + 1, W: r.W - 2}, r.Y+r.H/2, sampleStroke, a.look.text2)
			})
			a.figures(l.name, a.look.text2)
			a.figuresOf(value, a.look.text).Style(s.FontWeight(weightMedium), s.MinWidth(referenceLeast), s.TextAlign(s.End))
		})
}

// trendOff fades a button while what it shows on a chart is hidden.
func trendOff(on *ui.Signal[bool]) s.Attr {
	return s.Dynamic(func() s.Attr {
		if on.Get() {
			return s.Opacity(1)
		}
		return s.Opacity(referenceOff)
	})
}
