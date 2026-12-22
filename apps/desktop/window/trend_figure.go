package window

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The sizes of a figure under a chart, in points.
const (
	trendFigureSize = 19
	trendFigureIcon = 14
	trendFigureHead = 20
	trendTrack      = -0.4
)

// trendFigures builds the figures under the charts in one row, or in pairs. Each
// takes the style build is given.
func trendFigures(l trendLayout, build func(each s.Attr)) {
	row := ui.Row().Key("figures").Style(s.Align(s.Start), s.Justify(s.SpaceBetween), s.NoShrink(true), s.Margin(trendFiguresOver, 0, 0, 0))
	each := s.Of()
	if l.paired {
		row.Style(s.Wrap(true), s.GapY(trendRowGap))
		each = s.Width(s.Percent(percent * half))
	}
	row.Children(func() { build(each) })
}

// trendDot builds the round mark of a part of a chart in its color.
func trendDot(ink s.Color) {
	ui.Box().Style(s.Width(swatchSize), s.Height(swatchSize), s.Radius(swatchSize/2), s.NoShrink(true), s.Background(ink))
}
