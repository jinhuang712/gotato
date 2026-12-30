package window

import (
	"math"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	// squareCorner is the radius of a square's corners, as a part of its side.
	squareCorner = 0.245
	// squareUnit is the side a square is filled at before it takes its size, in
	// points. The toolkit rounds a fill to whole pixels, but not where a
	// transform moves it, so that a square glides between two pixels.
	squareUnit = 8
	// glideFrame is the time between two frames of a mark whose squares move.
	glideFrame = markFrame / 2
	// squareInk is how strong a square at rest is.
	squareInk = 0.66
)

// square is one square of a mark in a slot of toolIconSize points: its middle,
// its side, how strong its ink is, and how much blue is mixed into it.
type square struct{ x, y, side, ink, blue float64 }

// squares are the squares of a mark. One with no ink is not there.
type squares [4]square

// restingSquares are where the motion of a tool starts and ends: top left, top
// right, bottom left, bottom right.
var restingSquares = squares{
	{3.75, 3.75, 4.5, squareInk, 0}, {10.25, 3.75, 4.5, squareInk, 0},
	{3.75, 10.25, 4.5, squareInk, 0}, {10.25, 10.25, 4.5, squareInk, 0},
}

// markMotion is how the squares of a mark move, over and over.
type markMotion struct {
	period time.Duration
	// glides says that the squares move, which takes twice the frames that a
	// change of their ink does.
	glides bool
	// pose moves the resting squares to where they are at t of the period, from
	// 0 to 1.
	pose func(t float64, q *squares)
}

// The motions of the marks: of a Run that works, of a thought, and of each tool.
var (
	motionWorking  = &markMotion{2500 * time.Millisecond, false, poseWorking}
	motionThinking = &markMotion{2650 * time.Millisecond, true, poseThinking}
	motionRead     = &markMotion{2850 * time.Millisecond, true, poseRead}
	motionEdit     = &markMotion{3050 * time.Millisecond, true, poseEdit}
	motionWrite    = &markMotion{3150 * time.Millisecond, true, poseWrite}
	motionBash     = &markMotion{2750 * time.Millisecond, true, poseBash}
	motionSearch   = &markMotion{3800 * time.Millisecond, true, poseSearch}
	motionFetch    = &markMotion{2850 * time.Millisecond, true, poseFetch}
	motionView     = &markMotion{2850 * time.Millisecond, true, poseView}
	motionSkill    = &markMotion{3250 * time.Millisecond, true, poseSkill}
	motionRemember = &markMotion{2700 * time.Millisecond, true, poseRemember}
)

// draw paints the mark as it is now in r, and asks for its next frame. Its frames
// fall on those of the logo, so that the two wake the window together. Scrolled out
// of view it asks for none: a mark that reads what is visible paints anew as it
// comes back.
func (m *markMotion) draw(p *ui.Painter, r ui.Rect) {
	if r.Intersect(p.Visible()).Empty() {
		return
	}
	step := markFrame
	if m.glides {
		step = glideFrame
	}
	nextFrame(p, step)
	q := m.at(p.Now())
	q.draw(p, r, 1)
}

// nextFrame asks for the next frame of a mark, step after the last frame of the
// logo, or with the next one of it when that time has passed.
func nextFrame(p *ui.Painter, step time.Duration) {
	now := p.Now()
	last := now.Truncate(markFrame)
	next := last.Add(step)
	if !now.Before(next) {
		next = last.Add(markFrame)
	}
	p.RepaintAfter(next.Sub(now))
}

// at returns the pose at a point in time, including the instant a line stops.
func (m *markMotion) at(now time.Time) squares {
	q := restingSquares
	m.pose(float64(now.Sub(now.Truncate(m.period)))/float64(m.period), &q)
	return q
}

// draw paints the squares of a mark at the given opacity.
func (q *squares) draw(p *ui.Painter, r ui.Rect, opacity float64) { drawSquares(p, r, q[:], opacity) }

// drawSquares paints any number of squares in the slot r at the given opacity.
func drawSquares(p *ui.Painter, r ui.Rect, q []square, opacity float64) {
	ink := p.Theme().Resolve(colors.text)
	for _, sq := range q {
		if sq.ink *= opacity; sq.ink > 0 {
			sq.draw(p, r, ink)
		}
	}
}

// draw paints a square of a mark in the slot r, in the ink of the text.
func (sq *square) draw(p *ui.Painter, r ui.Rect, ink style.Color) {
	scale := float32(sq.side / squareUnit)
	at := ui.Matrix{A: scale, D: scale, X: r.X + float32(sq.x-sq.side/2), Y: r.Y + float32(sq.y-sq.side/2)}
	p.Transform(at, func() {
		p.Fill(ui.Rect{W: squareUnit, H: squareUnit}, ink.Mix(markBlue, float32(sq.blue)).Alpha(float32(sq.ink)), squareUnit*squareCorner)
	})
}

// lerp is the point u of the way from a to b.
func lerp(a, b, u float64) float64 { return a + (b-a)*u }

// ease is how far t is on its way from a to b, from 0 to 1, slow at both ends.
func ease(t, a, b float64) float64 {
	x := max(0, min((t-a)/(b-a), 1))
	return x * x * (3 - 2*x)
}

// pulse rises from 0 to 1 between a and b, and falls back between c and d.
func pulse(t, a, b, c, d float64) float64 { return ease(t, a, b) - ease(t, c, d) }

// shift moves a square u of the way to a place.
func (sq *square) shift(x, y, u float64) { sq.x, sq.y = lerp(sq.x, x, u), lerp(sq.y, y, u) }

// glow lights a square in blue, from its ink at rest at 0 to all of it at 1.
func (sq *square) glow(u float64) { sq.ink, sq.blue = lerp(squareInk, 1, u), u }

// size takes every square u of the way to a side.
func (q *squares) size(side, u float64) {
	for i := range q {
		q[i].side = lerp(q[i].side, side, u)
	}
}

// poseWorking chases a light around the squares, clockwise. The light swells and
// fades without a corner, and the four squares together stay equally bright.
func poseWorking(t float64, q *squares) {
	const dim, lit = 0.34, 0.96
	for i, j := range [...]int{0, 1, 3, 2} {
		wave := math.Pow(math.Cos(math.Pi*(t-float64(i)/4)), 4)
		q[j].glow(wave)
		q[j].ink = lerp(dim, lit, wave)
	}
}

// poseThinking bobs three dots in turn.
func poseThinking(t float64, q *squares) {
	*q = squares{}
	for i := range 3 {
		wave := pulse(math.Mod(t+1-0.09*float64(i), 1), 0, 0.3, 0.3, 0.64)
		q[i] = square{x: 2 + float64(i)*5, y: 7 - 1.4*wave, side: 3, ink: 0.42 + 0.52*wave}
	}
	q[1].blue = 1
}

// poseRead parts two lines and lights one after the other.
func poseRead(t float64, q *squares) {
	u, down := pulse(t, 0.05, 0.25, 0.72, 0.94), ease(t, 0.32, 0.59)
	q.size(4, u)
	for i := range q {
		way, lit := 1.0, down
		if i < 2 {
			way, lit = -1, 1-down
		}
		q[i].x += way * u
		q[i].y += way * 1.64 * u
		q[i].ink += u * (lit*0.5 - 0.22)
		if i%2 == 0 {
			q[i].blue = lit * u
		}
	}
}

// poseEdit swaps the two squares on the right around each other.
func poseEdit(t float64, q *squares) {
	out := pulse(t, 0.04, 0.23, 0.68, 0.91)
	sin, cos := math.Sincos(math.Pi * ease(t, 0.23, 0.68))
	x, wide, tall := 10.25-0.05*out, 2.1*out, 3.25+0.55*out
	q[1].x, q[1].y = x+sin*wide, 7-cos*tall
	q[3].x, q[3].y = x-sin*wide, 7+cos*tall
	q[1].side, q[3].side = 4.5-1.5*out, 4.5-1.5*out
	q[0].ink, q[2].ink = squareInk-0.27*out, squareInk-0.27*out
	q[1].glow(pulse(t, 0, 0.16, 0.75, 1))
	q[3].ink = squareInk + 0.22*out
}

// poseWrite lays the squares out as a line and inks them from left to right.
func poseWrite(t float64, q *squares) {
	u := pulse(t, 0.05, 0.20, 0.80, 0.96)
	across, level := pulse(t, 0.08, 0.225, 0.79, 0.93), pulse(t, 0.19, 0.32, 0.70, 0.81)
	q.size(2.72, u)
	for i, j := range [...]int{0, 2, 1, 3} {
		sq, at := &q[j], 0.3+float64(i)*0.11
		sq.x, sq.y = lerp(sq.x, 1.75+3.5*float64(i), across), lerp(sq.y, 7, level)
		wet := pulse(t, at-0.14, at, at+0.03, at+0.17)
		sq.glow(wet)
		sq.ink = lerp(squareInk, 0.36+0.52*ease(t, at-0.14, at), u) + 0.11*wet
	}
}

// poseBash makes a prompt of three squares, which nudges a cursor that
// dims and comes back.
func poseBash(t float64, q *squares) {
	u := pulse(t, 0.02, 0.22, 0.74, 0.95)
	step := pulse(t, 0.21, 0.35, 0.44, 0.6) + 0.6*pulse(t, 0.54, 0.67, 0.7, 0.84)
	q.size(3.5, u)
	q[0].shift(4+step, 2.25, u)
	q[1].shift(8.15+step, 7, u)
	q[2].shift(4+step, 11.75, u)
	q[3].shift(11.8, 11.75, u)
	for i := range 3 {
		q[i].ink = squareInk + 0.25*u
	}
	q[3].glow(u * (1 - 0.55*pulse(t, 0.32, 0.47, 0.51, 0.67)))
}

// searchPath is the way the squares of a search take around the slot, as steps
// from its middle.
var searchPath = [...][2]float64{
	{0, 0}, {-3.5, -3.5}, {0, -3.5}, {3.5, -3.5}, {3.5, 0}, {0, 0},
	{-3.5, 0}, {-3.5, 3.5}, {0, 3.5}, {3.5, 3.5}, {0, 0},
}

// poseSearch draws the squares together and scans the slot with them. They slow
// down at each step of the way, but do not stop.
func poseSearch(t float64, q *squares) {
	const steps = len(searchPath) - 1
	u := pulse(t, 0.02, 0.18, 0.81, 0.98)
	q.size(2.85, u)
	way := max(0, min((t-0.1)*12, float64(steps)))
	k := min(int(way), steps-1)
	from, to, part := searchPath[k], searchPath[k+1], way-float64(k)
	part = lerp(part, ease(part, 0, 1), 0.5)
	x, y := lerp(from[0], to[0], part), lerp(from[1], to[1], part)
	for i := range q {
		q[i].shift(5.25+3.5*float64(i%2)+x, 5.25+3.5*float64(i/2)+y, u)
	}
	q[3].glow(u)
}

// poseFetch drops the squares one after the other, as what a page sends down.
func poseFetch(t float64, q *squares) {
	u := pulse(t, 0.04, 0.21, 0.77, 0.96)
	q.size(3.55, u)
	for i := range q {
		x, top, at := 4+6*float64(i%2), 2.0, 0.35+0.1*float64(i%2)
		if i > 1 {
			top, at = 6.5, at-0.08
		}
		q[i].shift(x, top+5.45*ease(t, at, at+0.21), u)
		q[i].glow(u * pulse(t, at-0.08, at+0.08, at+0.12, at+0.28))
	}
}

// poseView opens the squares to the corners, as the frame of an image.
func poseView(t float64, q *squares) {
	u := pulse(t, 0.04, 0.29, 0.64, 0.94)
	q.size(3.5, u)
	for i := range q {
		q[i].shift(2+10*float64(i%2), 2+10*float64(i/2), u)
		q[i].ink = squareInk + 0.22*pulse(t, 0.24, 0.4, 0.5, 0.72)
	}
	q[1].glow(u)
}

// poseSkill scatters the squares and snaps them back into place one by one.
func poseSkill(t float64, q *squares) {
	ring := pulse(t, 0.03, 0.22, 0.24, 0.87)
	for i, turn := range [...]float64{2, 3, 0, 1} {
		at := 0.21 + 0.14*turn
		out := pulse(t, 0.03, 0.21, at, at+0.16)
		q[i].side -= 1.45 * out
		q[i].shift(1.8+10.4*float64(i%2), 1.8+10.4*float64(i/2), out)
		q[i].glow(pulse(t, at-0.06, at+0.1, at+0.14, at+0.3))
		q[i].ink -= 0.25 * ring * out
	}
}

// poseRemember lifts one square out of the four, which light up as it returns.
func poseRemember(t float64, q *squares) {
	pop, kept := pulse(t, 0.1, 0.32, 0.5, 0.72), 0.2*pulse(t, 0.54, 0.7, 0.76, 0.94)
	for i := range q {
		q[i].ink += kept
	}
	q[1].side -= 0.92 * pop
	q[1].shift(12, 2, pop)
	q[1].glow(pulse(t, 0.05, 0.28, 0.77, 0.96))
}
