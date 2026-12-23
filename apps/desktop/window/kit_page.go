package window

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The sizes of a page, in points.
const (
	// inspectionPad is the room beside a page, inspectionGap the room over it and
	// between two parts, and inspectionMost the width a wide one takes at most.
	inspectionPad  = 28
	inspectionGap  = 34
	inspectionMost = 950
	// inspectionInset is the room around the view, and in a row that reaches past
	// its column.
	inspectionInset = 7
	// headingSize is the text of the heading of a page and of a part of it, and
	// sectionHeadHeight the height of the title row of a section.
	headingSize       = 14
	sectionHeadHeight = cardRow + 4
	// contextRowHeight is the height of a row that opens, and contextRowGap the
	// room between its columns.
	contextRowHeight = 35
	contextRowGap    = 9
)

// pagePane gives a pane that scrolls a page its place, the room its row or
// column has left, and the fade toward an end with more past it.
func pagePane(pane ui.Element, place *ui.ScrollState) ui.Element {
	pane.TrackScroll(place).Style(s.Grow(1), s.MinHeight(0))
	fadeMore(pane, place, edgeFade)
	return pane
}

// inspectionColumn shapes the column a card's page is drawn in.
var inspectionColumn = s.Of(s.Width(s.Fill), s.MaxWidth(columnWidth), s.Margin(0, s.AutoMargin), s.Padding(inspectionGap, inspectionPad, inspectionPad, inspectionPad), s.Gap(gapLoose))

// inspectionPage builds a page that scrolls as a whole, as wide as wide at most.
func inspectionPage(wide float32, contents func()) {
	pagePane(ui.ScrollView(), ui.NewScrollState()).Children(func() {
		ui.Column().Style(inspectionColumn, s.MaxWidth(wide)).Children(contents)
	})
}

// headingRow builds a heading with what right builds at its end, which may be
// nil.
func headingRow(title string, right func()) {
	ui.Row().Style(s.Height(controlHeight), s.Margin(0, 0, gapTight, 0)).Children(func() {
		heading(title)
		ui.Spacer()
		if right != nil {
			right()
		}
	})
}

// heading builds the title of a part of a page.
func heading(title string) {
	ui.Text(title).Style(s.FontSize(headingSize), s.FontWeight(weightBold), s.SingleLine(true), s.NoShrink(true))
}

// section builds one section of a page: a title and its lines under it. It
// has no ground and no edge.
func (*kit) section(title string, lines func()) {
	ui.Column().Children(func() {
		ui.Row().Style(s.Height(sectionHeadHeight)).Children(func() {
			ui.Text(title).Style(s.FontSize(sizeUI), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
		})
		lines()
	})
}

// hint builds a quiet line of what a section holds when it holds nothing.
func (k *kit) hint(text string) {
	ui.Text(text).Style(s.FontSize(sizeUI), s.TextColor(k.look.muted), s.Padding(gapTight, 0))
}

// inspectionRow builds a row of a table that opens: line builds its columns,
// which stay in place, and body what shows under it.
func (k *kit) inspectionRow(key, title string, open *ui.Signal[bool], line, body func()) {
	row := k.foldButton(key, title, open).Style(s.Height(contextRowHeight), s.Padding(0, inspectionInset), s.Margin(0, -inspectionInset), s.Gap(contextRowGap))
	row.Children(func() {
		line()
		k.foldMark(open, iconSize)
	})
	ui.Show(open.Get, func() {
		k.block().Style(s.Radius(radiusControl), s.Padding(cardPadY, cardPadX), s.Margin(gapTight/2, 0, inspectionInset, 0), s.Gap(gapTight)).Children(body)
	})
}

// inspectionName builds the name of a row, which takes the room the figures
// leave.
func inspectionName(name string) ui.Element {
	return ui.Text(name).Style(s.Grow(1), s.MinWidth(0), s.FontSize(sizeUI), s.SingleLine(true))
}
