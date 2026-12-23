package window

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// edgeFade is how far, in points, the text fades as it scrolls under the
// header and behind the dock.
const edgeFade = 16

// fadeEdges fades a list's text out over edgeFade at its top and bottom
// edges, so that nothing is cut by a hard line, and fits the fade to the
// list's height as it changes.
func fadeEdges(list ui.Element) {
	size := list.Size()
	ui.Watch(func() float32 { return size.Get().Height }, func(h, _ float32) { maskEnds(list, h, edgeFade, 1, 1) })
}

// fadeMore fades a list out over reach toward an end with more past it. An
// end that is in view stays clear, and the fade comes as the list scrolls
// away from it.
func fadeMore(list ui.Element, place *ui.ScrollState, reach float32) {
	type ends struct{ height, over, under float32 }
	size := list.Size()
	ui.Watch(func() ends {
		return ends{size.Get().Height, min(place.Y()/reach, 1), min((place.MaxY()-place.Y())/reach, 1)}
	}, func(e, _ ends) { maskEnds(list, e.height, reach, e.over, e.under) })
}

// scrolling builds a view of what fn builds that scrolls once it is taller
// than most, and fades toward an end with more past it.
func scrolling(most float32, fn func()) ui.Element {
	place := ui.NewScrollState()
	view := ui.ScrollView().Style(s.MaxHeight(most)).Children(fn)
	view.TrackScroll(place)
	fadeMore(view, place, edgeFade)
	return view
}

// maskEnds fades a list of the given height over reach at both ends: at 1
// nothing is left at the very edge, and at 0 nothing fades.
func maskEnds(list ui.Element, height, reach, over, under float32) {
	if height <= 2*reach {
		list.Mask()
		return
	}
	solid := s.RGB(0, 0, 0)
	at := reach / height
	list.Mask(ui.Mask{Image: ui.LinearGradient{Angle: straightDown, Stops: []ui.GradientStop{
		{Color: solid.Alpha(1 - over)}, {Color: solid, At: at}, {Color: solid, At: 1 - at}, {Color: solid.Alpha(1 - under), At: 1},
	}}})
}

// straightDown is the angle of a gradient from top to bottom, in degrees.
const straightDown = 180

// outputBlock builds a filled block of text in the code font that follows
// what text reads, can be selected, and scrolls once it is taller than
// toolBodyMax.
func (k *kit) outputBlock(text func() string) {
	ui.ScrollView().Style(s.MaxHeight(toolBodyMax), s.Radius(radiusBlock), s.Background(k.look.fill)).Children(func() {
		ui.Text(text).Selectable().Style(s.Font("monospace"), s.FontSize(sizeCode), s.LineHeight(lineHeight), s.TextColor(k.look.text2), s.Padding(gapLoose+2, toolPad))
	})
}

// table builds rows in lines of as many columns as the table has, with over
// above them. A column of figures is as wide as the widest, and a name is
// never cut, so that what a column says is whole.
func (k *kit) table(t tableLook, over float32, rows []tableRow) {
	if len(rows) == 0 {
		return
	}
	ui.Column().Style(s.Margin(over, 0, 0, 0), s.NoShrink(true)).Children(func() {
		for part := range slices.Chunk(rows, t.columns) {
			ui.Row().Style(s.Height(t.tall), s.Gap(listApart), s.NoShrink(true)).Children(func() {
				for _, r := range part {
					k.tableCell(t, r)
				}
				for range t.columns - len(part) {
					ui.Spacer().Style(s.Basis(0))
				}
			})
		}
	})
}

// tableCell builds one row of a table.
func (k *kit) tableCell(t tableLook, r tableRow) {
	ui.Row().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(tableGap)).Children(func() {
		if r.mark != nil {
			r.mark()
		}
		ui.Text(r.name).Style(s.FontSize(t.size), s.TextColor(k.look.text2), s.SingleLine(true), s.Grow(1), s.MinWidth(textWidth(r.name, t.size)))
		k.tableFigure(r.share, t.share, t.size, k.look.muted)
		k.tableFigure(r.value, t.value, t.size, k.look.text)
	})
}

// tableFigure builds one figure of a row in a column wide points wide, with its
// end in line with the others'. A table with no such column leaves it out.
func (k *kit) tableFigure(text string, wide, size float32, ink s.Color) {
	if wide == 0 {
		return
	}
	k.figures(text, ink).Style(s.FontSize(size), s.Width(wide), s.TextAlign(s.End))
}

// swatchSize is the size of the mark of a part of a bar or of a chart, in points.
const swatchSize = 8

// swatch builds the mark of a row that stands for a part of a bar, a square in
// the color look.parts has at i.
func (k *kit) swatch(i int) func() {
	return func() {
		ui.Row().Style(s.Width(tableMark), s.Justify(s.Center), s.NoShrink(true)).Children(func() { k.partMark(i) })
	}
}

// partMark builds the mark of part i of a request: a small square in its
// color.
func (k *kit) partMark(i int) {
	ui.Box().Style(s.Width(swatchSize), s.Height(swatchSize), s.NoShrink(true), s.Radius(partsRound), s.Background(k.look.parts[i]))
}

// glyph builds the mark of a row that stands for a thing, an icon in the
// secondary color.
func (k *kit) glyph(svg *ui.SVG) func() {
	return func() {
		ui.Icon(svg).Style(s.Width(tableMark), s.Height(tableMark), s.NoShrink(true), s.TextColor(k.look.text2))
	}
}

// wideBox rebuilds a measurement only when its grid changes.
func (*kit) wideBox(layout gridLayout, build func(g grid)) {
	box := ui.Column().Style(s.NoShrink(true))
	size := box.Size()
	box.Children(func() {
		ui.DynamicOn(func() grid { return layout(size.Get().Width) }, build)
	})
}
