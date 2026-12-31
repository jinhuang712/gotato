package window

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// swatchSize is the size of the mark of a part of a bar or of a chart, in points.
const swatchSize = 8

// The measures of the tables of the cost and the cache, in points.
const (
	// tableGap is the room between a mark, a name and the figures after it,
	// and tableMark the width of a mark, which a square and an icon share.
	tableGap  = 7
	tableMark = 13
	// tableTall is the height of a line of a table in the sidebar.
	tableTall = 22
	// tableOver is the room over a table under another, and tableThree the
	// least width inside a card that three columns are laid out in: one in
	// the sidebar, which is narrower, and three over the composer.
	tableOver  = cardBarUnder - 4
	tableThree = 500
	// tableColumns is how many columns the large card sets a table in over the
	// composer.
	tableColumns = 3
)

// tableRow is one line of a table in a card: an optional mark, a name, and at
// its end a share and a value, either of which may be empty.
type tableRow struct {
	mark         func()
	name         string
	share, value string
}

// grid is how the large card sets its tables: in columns, in a size of text, in
// lines as high as tall.
type grid struct {
	columns int
	size    float32
	tall    float32
}

// gridOf is the grid of a large card that is wide inside: three columns where
// they fit, and one where they do not.
func gridOf(wide float32) grid {
	if wide >= tableThree {
		return grid{tableColumns, sizeCardPart, cardPart}
	}
	return grid{1, sizeCaption, tableTall}
}

// column is the grid with one column, in the size and the lines of g.
func (g grid) column() grid {
	g.columns = 1
	return g
}

// inside is the width inside a card that stands as wide as room.
func inside(room float32) float32 { return room - 2*cardBorder - 2*cardPadX }

// height is the height of a table of so many rows, with over above it.
func (g grid) height(rows int, over float32) float32 {
	if rows == 0 {
		return 0
	}
	return over + g.tall*float32((rows+g.columns-1)/g.columns)
}

// tableLook is how a table is set: its grid, and the widths of its columns of
// figures, which are as wide as the widest figure in them so that they stand
// in line.
type tableLook struct {
	grid

	share, value float32
}

// look measures the figures of the tables that stand together in one grid.
func (g grid) look(tables ...[]tableRow) tableLook {
	t := tableLook{grid: g}
	for _, rows := range tables {
		for _, r := range rows {
			if r.share != "" {
				t.share = max(t.share, textWidth(r.share, g.size))
			}
			if r.value != "" {
				t.value = max(t.value, textWidth(r.value, g.size))
			}
		}
	}
	return t
}

// gridLayout is the layout of a table in the width it has, with the type and the
// spacing of the card it is on.
type gridLayout func(width float32) grid

// chartHeight is the height of a chart beside the table, which grows with its
// rows.
func (g grid) chartHeight() float32 { return curveTall * g.tall / tableTall }

// wideBox rebuilds a measurement only when its grid changes.
func wideBox(layout gridLayout, build func(g grid)) {
	box := ui.Column().Style(s.NoShrink(true))
	size := box.Size()
	box.Children(func() {
		ui.DynamicOn(func() grid { return layout(size.Get().Width) }, build)
	})
}

// threeColumns sets a chart and two tables side by side in a card that is wide
// enough. The tables start level with each other, for one can have fewer lines.
func threeColumns(chart func() ui.Element, first, second func()) {
	column := s.Of(s.Grow(1), s.Basis(0), s.MinWidth(0))
	ui.Row().Style(s.Margin(curveSide, 0, 0, 0), s.Gap(listApart), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		chart().Style(column)
		for _, build := range []func(){first, second} {
			ui.Column().Style(column, s.AlignSelf(s.Start)).Children(build)
		}
	})
}

// table builds rows in lines of as many columns as the table has, with over
// above them. A column of figures is as wide as the widest, and a name is
// never cut, so that what a column says is whole.
func table(t tableLook, over float32, rows []tableRow) {
	if len(rows) == 0 {
		return
	}
	ui.Column().Style(s.Margin(over, 0, 0, 0), s.NoShrink(true)).Children(func() {
		for part := range slices.Chunk(rows, t.columns) {
			ui.Row().Style(s.Height(t.tall), s.Gap(listApart), s.NoShrink(true)).Children(func() {
				for _, r := range part {
					tableCell(t, r)
				}
				for range t.columns - len(part) {
					ui.Spacer().Style(s.Basis(0))
				}
			})
		}
	})
}

// tableCell builds one row of a table.
func tableCell(t tableLook, r tableRow) {
	ui.Row().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(tableGap)).Children(func() {
		if r.mark != nil {
			r.mark()
		}
		ui.Text(r.name).Style(s.FontSize(t.size), s.TextColor(colors.text2), s.SingleLine(true), s.Grow(1), s.MinWidth(textWidth(r.name, t.size)))
		tableFigure(r.share, t.share, t.size, colors.muted)
		tableFigure(r.value, t.value, t.size, colors.text)
	})
}

// tableFigure builds one figure of a row in a column wide points wide, with its
// end in line with the others'. A table with no such column leaves it out.
func tableFigure(text string, wide, size float32, ink s.Color) {
	if wide == 0 {
		return
	}
	figures(text, ink).Style(s.FontSize(size), s.Width(wide), s.TextAlign(s.End))
}

// cell builds one right-aligned number of a fixed width.
func cell(text string, width float32, ink s.Color) ui.Element {
	return ui.Text(text).Style(s.Width(width), s.NoShrink(true), s.TextAlign(s.End), s.FontSize(sizeUI), s.FontFeatures("tnum"), s.TextColor(ink), s.SingleLine(true))
}

// swatch builds the mark of a row that stands for a part of a bar, a square in
// its color.
func swatch(ink s.Color) func() {
	return func() {
		ui.Row().Style(s.Width(tableMark), s.Justify(s.Center), s.NoShrink(true)).Children(func() { partMark(ink) })
	}
}

// partMark builds the mark of a part of a bar: a small square in its color.
func partMark(ink s.Color) {
	ui.Box().Style(s.Width(swatchSize), s.Height(swatchSize), s.NoShrink(true), s.Radius(partsRound), s.Background(ink))
}

// glyph builds the mark of a row that stands for a thing, an icon in the
// secondary color.
func glyph(svg *ui.SVG) func() {
	return func() {
		ui.Icon(svg).Style(s.Width(tableMark), s.Height(tableMark), s.NoShrink(true), s.TextColor(colors.text2))
	}
}
