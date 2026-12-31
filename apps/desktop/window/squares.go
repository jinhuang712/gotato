package window

import (
	"cmp"
	"math"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// squareRound rounds the corners of a square, as a share of its side: the ratio
// of the logo.
const squareRound = markCornerRatio

// squareGrid is a grid of the small squares that a card draws an amount with:
// the side of one and the room between two, in points, and how many stand in a
// row and in a column. One with no columns has as many as its room is wide.
type squareGrid struct {
	side, gap     float32
	columns, rows int
}

// The grids of the cards. A whole is shared out over a hundred squares beside a
// table, over a strip as wide as the card, or over a few beside a title. A
// skyline has a column to a request.
var (
	hundredSquares = squareGrid{side: 4, gap: 2, columns: 10, rows: 10}
	stripSquares   = squareGrid{side: 6, gap: 2, rows: 3}
	titleSquares   = squareGrid{side: 6, gap: 2, columns: 5, rows: 1}
	skySquares     = squareGrid{side: 6, gap: 2, rows: 7}
	// The two under the figure of a small card.
	lowStripSquares = squareGrid{side: 4, gap: 2, rows: 2}
	lowSkySquares   = squareGrid{side: 4, gap: 2, rows: 3}
)

// span is the length of so many squares in a line, in points.
func (g squareGrid) span(squares int) float32 { return float32(squares)*(g.side+g.gap) - g.gap }

// holds is how many squares stand in a line so many points long.
func (g squareGrid) holds(room float32) int { return max(int((room+g.gap)/(g.side+g.gap)), 1) }

func (g squareGrid) tall() float32 { return g.span(g.rows) }

// within is the grid in a room so many points wide.
func (g squareGrid) within(room float32) squareGrid {
	if g.columns == 0 {
		g.columns = g.holds(room)
	}
	return g
}

// box builds the room the grid is drawn in.
func (g squareGrid) box(draw func(g squareGrid, p *ui.Painter, r ui.Rect)) ui.Element {
	width := s.Width(s.Fill)
	if g.columns > 0 {
		width = s.Width(g.span(g.columns))
	}
	return ui.Box().Style(width, s.Height(g.tall()), s.NoShrink(true)).
		Draw(func(p *ui.Painter, r ui.Rect) { draw(g.within(r.W), p, r) })
}

// fill draws one square of the grid in the box r.
func (g squareGrid) fill(p *ui.Painter, r ui.Rect, column, row int, ink s.Color) {
	step := g.side + g.gap
	p.Fill(ui.Rect{X: r.X + float32(column)*step, Y: r.Y + float32(row)*step, W: g.side, H: g.side}, ink, g.side*squareRound)
}

// place is where the square i of a whole stands. They fill the short way first,
// a strip column by column and a block row by row, as the table beside it reads.
func (g squareGrid) place(i int) (column, row int) {
	if g.rows < g.columns {
		return i / g.rows, i % g.rows
	}
	return i % g.columns, i / g.columns
}

// squarePart is an amount that takes its share of some squares, in its color.
type squarePart struct {
	amount float64
	ink    s.Color
}

func amountOf(parts []squarePart) float64 {
	sum := 0.0
	for _, part := range parts {
		sum += part.amount
	}
	return sum
}

// dealt shares squares out to parts by their amounts. The squares that are left
// over go to the parts that come nearest to one more.
func dealt(parts []squarePart, squares int) []int {
	out := make([]int, len(parts))
	whole := amountOf(parts)
	if whole <= 0 {
		return out
	}
	rest := make([]float64, len(parts))
	order := make([]int, len(parts))
	left := squares
	for i, part := range parts {
		exact := part.amount / whole * float64(squares)
		out[i] = int(math.Floor(exact))
		rest[i], order[i] = exact-math.Floor(exact), i
		left -= out[i]
	}
	slices.SortStableFunc(order, func(x, y int) int { return cmp.Compare(rest[y], rest[x]) })
	for _, i := range order[:min(max(left, 0), len(order))] {
		out[i]++
	}
	return out
}

// dealtToAll is dealt with a square at least for every part there is, taken from
// the one with the most, so that a small part of a whole still shows.
func dealtToAll(parts []squarePart, squares int) []int {
	out := dealt(parts, squares)
	for i, part := range parts {
		if part.amount <= 0 || out[i] > 0 {
			continue
		}
		most := slices.Index(out, slices.Max(out))
		if out[most] < 2 {
			break
		}
		out[most]--
		out[i]++
	}
	return out
}

// shareSquares builds a whole as squares, each part with its share of them. With
// nothing to share all of them are empty.
func shareSquares(g squareGrid, parts []squarePart) ui.Element {
	if amountOf(parts) <= 0 {
		parts = []squarePart{{1, colors.fill2}}
	}
	return g.box(func(g squareGrid, p *ui.Painter, r ui.Rect) {
		at := 0
		for i, n := range dealtToAll(parts, g.columns*g.rows) {
			for range n {
				column, row := g.place(at)
				g.fill(p, r, column, row, parts[i].ink)
				at++
			}
		}
	})
}

// besideHundred builds the lines of a medium card beside a hundred squares, which
// share out what the lines split.
func besideHundred(parts []squarePart, lines func()) {
	ui.Row().Style(s.Margin(listOver, 0, 0, 0), s.Gap(squaresApart), s.NoShrink(true)).Children(func() {
		shareSquares(hundredSquares, parts)
		ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(lines)
	})
}

// squaresApart is the room between the chart of a medium card and its lines.
const squaresApart = 16

// besideHundredTall is the height of so many lines beside a hundred squares.
func besideHundredTall(lines int) float32 {
	return listOver + max(hundredSquares.tall(), float32(lines)*kindRow)
}

// skyline is some requests in the order they were made, each a column of squares
// as high as its share of the highest one in view.
type skyline struct {
	name     string
	requests int
	// parts are what a request comes to, from the foot of its column up, and tip
	// says the same in words.
	parts func(i int) []squarePart
	tip   func(i int) tipWords
}

// build builds the last requests that the room is wide enough for. The columns
// with no request yet are an empty square each.
func (l skyline) build(room *roomView, g squareGrid) ui.Element {
	box := g.box(l.paint).Label(l.name)
	at := ui.NewSignal(-1)
	box.OnPointerMove(func(x, _ float32) {
		g := g.within(box.LayoutBounds().W)
		at.Set(min(l.first(g)+int((x+g.gap/2)/(g.side+g.gap)), l.requests-1))
	})
	box.OnHover(func(in bool) {
		if !in {
			at.Set(-1)
		}
	})
	tellValues(box, func() tipWords {
		i := at.Get()
		if i < 0 {
			i = l.requests - 1
		}
		return l.tip(i)
	})
	return room.besideOverview(box)
}

// first is the first request in view.
func (l skyline) first(g squareGrid) int { return max(l.requests-g.columns, 0) }

func (l skyline) paint(g squareGrid, p *ui.Painter, r ui.Rect) {
	first, peak := l.first(g), 0.0
	for i := first; i < l.requests; i++ {
		peak = max(peak, amountOf(l.parts(i)))
	}
	for column := range g.columns {
		var parts []squarePart
		if i := first + column; i < l.requests {
			parts = l.parts(i)
		}
		g.tower(p, r, column, parts, g.height(amountOf(parts), peak))
	}
}

// tower draws a column of the grid so many squares high, shared out to parts from
// its foot up, or one empty square where it has none.
func (g squareGrid) tower(p *ui.Painter, r ui.Rect, column int, parts []squarePart, squares int) {
	if squares == 0 {
		g.fill(p, r, column, g.rows-1, colors.fill2)
		return
	}
	row := g.rows
	for part, n := range dealt(parts, squares) {
		for range n {
			row--
			g.fill(p, r, column, row, parts[part].ink)
		}
	}
}

// height is how many squares high an amount stands where peak fills the grid.
// One that is there has a square at least.
func (g squareGrid) height(amount, peak float64) int {
	if amount <= 0 || peak <= 0 {
		return 0
	}
	return max(int(math.Round(amount/peak*float64(g.rows))), 1)
}
