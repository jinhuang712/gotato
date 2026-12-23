package window

// The measures of the tables of the cost and the cache, in points.
const (
	// tableGap is the room between a mark, a name and the figures after it,
	// and tableMark the width of a mark, which a square and an icon share.
	tableGap  = 7
	tableMark = 13
	// tableTall is the height of a line of a table in the sidebar.
	tableTall = 22
	// tableOver is the room over a table under another, tableOverWide the
	// room over the first of the tables in three columns, and tableThree the
	// least width inside a card that three columns are laid out in: one in
	// the sidebar, which is narrower, and three over the composer.
	tableOver     = cardBarUnder - 4
	tableOverWide = cardBarUnder - 2
	tableThree    = 500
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
	columns   int
	size      float32
	tall      float32
	firstOver float32
}

// gridOf is the grid of a large card that is wide inside: three columns where
// they fit, and one where they do not.
func gridOf(wide float32) grid {
	if wide >= tableThree {
		return grid{tableColumns, sizeCardPart, cardPart, tableOverWide}
	}
	return grid{1, sizeCaption, tableTall, tableOver}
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

// placeGrid is the layout of the table of a card, which takes three columns over
// the composer until its width is known.
func (v *cardsView) placeGrid(card string) gridLayout {
	return func(width float32) grid {
		if width == 0 && v.a.prefs.Peek().card(card).Place == placeComposer {
			return gridOf(tableThree)
		}
		return gridOf(width)
	}
}

// chartHeight is the height of a chart beside the table, which grows with its
// rows.
func (g grid) chartHeight() float32 { return curveTall * g.tall / tableTall }
