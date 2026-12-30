package window

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	// sideRowsMost is the most rows a card has under its title: one for its
	// place and one for each value. A running time stands for the last update.
	sideRowsMost = 5
	// sideRowsGap is the room between two of them, in points.
	sideRowsGap = 1
	// placeOutdent brings the ink of a place's icon in line with the title, as
	// valueOutdent does that of a value's.
	placeOutdent = 2
	placeApart   = 3
)

// placeLook is how the name of a place looks.
var placeLook = style.Of(style.FontSize(sizeCaption), style.TextColor(colors.text2), style.SingleLine(true))

// sideRow is one row under a card's title: a place or a value at its start, and
// a value at its end. Each may be missing.
type sideRow struct {
	place       symbol
	left, right sidePart
}

// sideRows are the rows under a card's title. Both the drawing and the sizing of
// a card follow them. They hold no text, so a value that changes and still fits
// only updates its text.
type sideRows struct {
	rows [sideRowsMost]sideRow
	n    int
}

// rows lays out the visible details. Elapsed time takes the place of the
// last update on the card, while the tooltip keeps both. Only an update
// can share a row with the source.
func (f cardFacts) rows(ctx *ui.Context) sideRows {
	var r sideRows
	if f.minimal {
		return r
	}
	elapsed, updated, created := f.values.with(showElapsed), f.values.with(showUpdated), f.values.with(showCreated)
	if elapsed.kind != 0 {
		updated = sideValue{}
	}
	if created.kind == updated.kind {
		created = sideValue{}
	}
	if place := f.place(); place.kind != lineNone {
		row := sideRow{place: place.icon}
		if fitsPlace(ctx, place.text, updated) {
			row.right, updated = updated.sidePart, sideValue{}
		}
		r.add(row)
	}
	r.add(sideRow{left: elapsed.sidePart})
	r.add(sideRow{left: updated.sidePart})
	r.add(sideRow{left: created.sidePart})
	r.pair(ctx, f.values.with(showExchanges), f.values.with(showContext))
	return r
}

// add adds a row, unless it is empty.
func (r *sideRows) add(row sideRow) {
	if row != (sideRow{}) {
		r.rows[r.n] = row
		r.n++
	}
}

// pair adds two values at the ends of one row, or each at the start of its own
// when one is missing or they do not fit together.
func (r *sideRows) pair(ctx *ui.Context, left, right sideValue) {
	if left.kind != 0 && right.kind != 0 && left.width(ctx)+gapTight+right.width(ctx) <= cardTextWidth+valueOutdent {
		r.add(sideRow{left: left.sidePart, right: right.sidePart})
		return
	}
	r.add(sideRow{left: left.sidePart})
	r.add(sideRow{left: right.sidePart})
}

// fitsPlace reports whether a value fits in the row of a place beside its whole
// name.
func fitsPlace(ctx *ui.Context, name string, v sideValue) bool {
	if v.kind == 0 {
		return false
	}
	return iconSize+placeApart+shapedWidth(ctx, name, placeLook)+gapTight+v.width(ctx) <= cardTextWidth+placeOutdent
}

// height is how tall the rows are together, with the room over them.
func (r *sideRows) height() float32 {
	if r.n == 0 {
		return 0
	}
	return float32(underGap + r.n*sideCaptionHeight + (r.n-1)*sideRowsGap)
}

// indent is how far a row starts from the left, so that what it starts with
// lines up with the title.
func (row sideRow) indent() float32 {
	switch {
	case row.place.svg != nil:
		return rowIndent - placeOutdent
	case row.left.icons != 0:
		return rowIndent - valueOutdent
	}
	return rowIndent
}

// belowTitle builds the rows under a card's title.
func (c sideCard) belowTitle() {
	ctx := ui.Current()
	ui.DynamicOn(func() sideRows { return c.facts.Get().rows(ctx) }, func(r sideRows) {
		for at, row := range r.rows[:r.n] {
			c.row(at, row)
		}
	})
}

func (c sideCard) row(at int, row sideRow) {
	over := float32(sideRowsGap)
	if at == 0 {
		over = underGap
	}
	ui.Row().Key(-at-1).Style(style.Height(sideCaptionHeight), style.NoShrink(true), style.Margin(over, 0, 0, row.indent()),
		style.Gap(gapTight), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
		if row.place.svg != nil {
			c.placeName(row.place)
		}
		if row.left.kind != 0 {
			c.value(row.left, style.Start)
		}
		if row.right.kind != 0 {
			c.value(row.right, style.End)
		}
	})
}

// placeName builds the icon and the name of a card's place. The name gives way
// when it is longer than the row.
func (c sideCard) placeName(icon symbol) {
	ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(placeApart), style.Align(style.Center)).Children(func() {
		sidePlaceMark(icon, headIcon)
		ui.Text(func() string { return c.facts.Get().place().text }).Style(placeLook, style.Grow(1), style.MinWidth(0))
	})
}
