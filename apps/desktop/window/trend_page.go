package window

import (
	"github.com/egoist/mygo/ui"

	s "github.com/egoist/mygo/style"
)

// The sizes of the page of an expanded view with charts, in points.
const (
	// trendPaired is the width under which the figures stand in pairs.
	trendPaired = 620
	trendRowGap = 14
	// trendLow is the height of the pane under which nothing in it stays in view
	// while the rest scrolls.
	trendLow = 480
	// trendFiguresOver is the room over the figures.
	trendFiguresOver = 25
	trendNotePad     = 15
	// trendEmpty is the least height of what stands in place of the charts.
	trendEmpty     = 260
	trendEmptyIcon = 25
	trendHeadTall  = 29
	trendHeadIcon  = 17
	trendReadSize  = 18
	// trendApart is the room over the heading of a chart under another.
	trendApart = 11
	// trendRowTall is the height of a row of the list under the charts.
	trendRowTall = 32
)

// trendLayout is how a narrow view arranges its parts: what stands beside the
// name of a chart stacked under it, and the figures in pairs. low says the pane
// has no height to keep a part in view while the rest scrolls.
type trendLayout struct{ stacked, paired, low bool }

// trendPage builds a view with charts, as high as the pane or higher, which
// scrolls. The headings stack under the width stacked. main builds the charts,
// and under builds what stands below them, given their element.
func trendPage(key string, stacked float32, main func(layout ui.Reader[trendLayout]), under func(charts ui.Element)) {
	scroll := pagePane(ui.ScrollView().Key(key), ui.NewScrollState())
	pane := scroll.Size()
	scroll.Children(func() {
		charts := ui.Column().Style(inspectionColumn, s.MaxWidth(inspectionMost), s.NoShrink(true), s.Gap(0), s.MinHeight(func() float32 { return pane.Get().Height }))
		size := charts.Size()
		layout := ui.NewMemo(func() trendLayout {
			width := size.Get().Width - 2*inspectionPad
			return trendLayout{stacked: width < stacked, paired: width < trendPaired, low: pane.Get().Height < trendLow}
		})
		charts.Children(func() { main(layout) })
		under(charts)
	})
}

// trendTitle is the name of a chart and its reading. A reading of nothing takes
// no room but least, and a note stands after it, which gives way to what stands
// at the right when it cuts.
type trendTitle struct {
	mark       *ui.SVG
	ink        s.Color
	name, unit string
	read       func() string
	least      float32
	note       func() string
	cuts       bool
}

// trendRow is the look of a row of the list under the charts.
var trendRow = s.Of(s.Height(trendRowTall), s.Padding(0, gapTight), s.Margin(0, -gapTight), s.Radius(radiusPick), ground)
