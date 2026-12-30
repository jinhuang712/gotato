package scenes

import "math"

// Rows is how many rows of cells a scene has.
const Rows = 11

// ground is the lowest row of a scene, which lies on the composer.
const ground = Rows - 1

// The marks of the cells: three strengths of the ink, and the one blue. In the
// rows of a sprite noMark leaves a cell as it is, and hole takes one out, as an
// eye does.
const (
	faint  = '1'
	middle = '2'
	strong = '3'
	blue   = 'b'
	hole   = 'o'
	noMark = '.'
)

// Field is the cells of a scene at one beat. Its columns count from the middle,
// so that the same scene fills a narrow window or a wide one.
type Field struct {
	half  int
	cells []byte
}

// Empty is a field with no cell lit, of half columns to each side of the middle
// one.
func Empty(half int) *Field {
	return &Field{half: half, cells: make([]byte, Rows*(2*half+1))}
}

// Half is how many columns the field has to each side of the middle one.
func (f *Field) Half() int { return f.half }

// Cell is a cell as it is painted: how strong its ink is, from 0 for none to 1,
// and how much of it is blue.
type Cell struct{ Ink, Blue float64 }

// lit are the cells by their mark.
var lit = map[byte]Cell{faint: {Ink: 0.2}, middle: {Ink: 0.48}, strong: {Ink: 0.86}, blue: {Ink: 1, Blue: 1}}

// Cell is the cell in column x of row y.
func (f *Field) Cell(x, y int) Cell { return lit[f.cells[f.place(x, y)]] }

// Toward is a cell u of the way to what it is next. One that comes or goes keeps
// its color and changes its ink alone.
func (c Cell) Toward(next Cell, u float64) Cell {
	if c.Ink == 0 {
		c.Blue = next.Blue
	}
	if next.Ink == 0 {
		next.Blue = c.Blue
	}
	return Cell{Ink: c.Ink + (next.Ink-c.Ink)*u, Blue: c.Blue + (next.Blue-c.Blue)*u}
}

// place is where the cells hold column x of row y.
func (f *Field) place(x, y int) int { return y*(2*f.half+1) + x + f.half }

// put marks a cell. A later mark covers an earlier one, and one past the edge
// of the field is not there.
func (f *Field) put(x, y int, mark byte) {
	if x < -f.half || x > f.half || y < 0 || y >= Rows || mark == noMark {
		return
	}
	if mark == hole {
		mark = 0
	}
	f.cells[f.place(x, y)] = mark
}

// sprite puts rows of marks with their top left corner at x, y.
func (f *Field) sprite(x, y int, rows ...string) {
	for dy, row := range rows {
		for dx := range len(row) {
			f.put(x+dx, y+dy, row[dx])
		}
	}
}

// line gives every column of row y its mark.
func (f *Field) line(y int, mark func(x int) byte) {
	for x := -f.half; x <= f.half; x++ {
		f.put(x, y, mark(x))
	}
}

// floor covers the lowest row with faint cells.
func (f *Field) floor() { f.line(ground, func(int) byte { return faint }) }

// hills fills each column up from the ground to a height.
func (f *Field) hills(height func(x int) int, mark byte) {
	for x := -f.half; x <= f.half; x++ {
		for y := Rows - height(x); y < Rows; y++ {
			f.put(x, y, mark)
		}
	}
}

// along places something every step columns over the whole width and a little
// past it. k counts the places, and is 0 at offset.
func (f *Field) along(step, offset int, place func(x, k int)) {
	for k := -div(f.half+step+offset, step); k <= div(f.half+step-offset, step); k++ {
		place(k*step+offset, k)
	}
}

// mod is the rest of a by n, which is never below 0.
func mod(a, n int) int { return ((a % n) + n) % n }

// div is how many times n goes into a, rounded down also below 0.
func div(a, n int) int { return (a - mod(a, n)) / n }

// abs is how far x is from the middle column.
func abs(x int) int { return max(x, -x) }

// pick takes the entry of a list for a count that goes round it.
func pick[T any](list []T, i int) T { return list[mod(i, len(list))] }

// round takes a number to the nearest whole one, and a half up.
func round(v float64) int { return int(math.Floor(v + 0.5)) }

// scatter is a fixed number from 0 up to 1 for a whole one, which spreads the
// stars and the snow.
func scatter(n int) float64 {
	const stride, spread = 127.1, 43758.5453
	v := math.Sin(float64(n)*stride) * spread
	return v - math.Floor(v)
}

// wave is a hill of the given height in a row of them.
func wave(x int, height, pace, start float64) int {
	return round(height * math.Sin(float64(x)*pace+start))
}

// swell is the mark of a column of water at t.
func swell(x, t int) byte {
	if mod(x+t, 7) < 3 {
		return middle
	}
	return faint
}

// water gives row y the waves at t.
func (f *Field) water(y, t int) { f.line(y, func(x int) byte { return swell(x, t) }) }

// sway is 0 or 1 for a row of something that wavers, as steam and weed do.
func sway(n int) int {
	if mod(n, 4) < 2 {
		return 0
	}
	return 1
}
