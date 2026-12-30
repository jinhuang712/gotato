package window

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// dropHint says, while files are dragged over the window, that letting go
// attaches them: a small pill on the composer's upper edge, a thin ring around
// it, and a square that comes to each of its corners. What the composer holds
// stays in view, and nothing in it moves.
func (h *handing) dropHint() {
	ui.Show(h.over, func() {
		ui.Box().Key("drop-ring").Style(filling, s.Radius(radiusComposer), s.Shadow(s.BoxShadow{Spread: dropRing, Color: colors.line2, Inset: true}), dropMotion)
		dropCorners()
		ui.Row().Key("drop-hint").Style(s.Position(s.Absolute), s.Top(-dropPill/2), s.Left(0), s.Width(s.Fill), s.Justify(s.Center), pillUp).Children(func() {
			ui.Row().Style(s.Height(dropPill), s.Padding(0, dropPad), s.Radius(dropPill/2), s.Background(colors.solid), s.TextColor(colors.onSolid)).Children(func() {
				ui.Text("Drop to attach").Style(s.FontSize(sizeCaption), s.FontWeight(weightMedium), s.SingleLine(true))
			})
		})
	})
}

// dropRing is the width of the ring around the composer while files are
// dragged over the window, dropPill the height of the pill on it, and dropPad
// the room at each end of the pill.
const (
	dropRing = 1
	dropPill = 22
	dropPad  = 10
)

// dropMotion is how the ring of the drop hint comes, and pillUp how its pill
// comes and goes, which rises a little onto the ring. The ring leaves at once:
// one on its way out would keep its height while a drop opens the composer.
var (
	dropMotion = s.Of(s.Enter(s.Opacity(0)), ui.Animate(&ui.Transition{Animation: fadeMotion, Opacity: true}))
	pillUp     = s.Of(s.Enter(s.Opacity(0), s.Y(dropRise)), s.Exit(s.Opacity(0), s.Y(dropRise)), ui.Animate(&ui.Transition{Animation: fadeMotion, Opacity: true, Pose: true}))
)

// dropRise is how far the pill rises, in points.
const dropRise = 4

// The squares at the corners of the composer while files are dragged over the
// window, in points: how far outside of it they start and how far inside they
// rest, both counted along each edge to their middle, their side, and the room
// around the composer that they are drawn in.
const (
	dropFrom = 10.15
	dropRest = 1.9
	dropSide = 4.6
	dropRoom = 14
)

// The ink of those squares and how much blue is mixed into it.
const (
	dropInk  = 0.80
	dropBlue = 0.88
)

// dropCome is how long the squares take to come, and dropSeen the part of it
// after which they have all of their ink.
const (
	dropCome = 600 * time.Millisecond
	dropSeen = 0.33
)

// dropCorners builds the squares that come from outside to the corners of the
// composer and rest there. They leave at once, as the ring does.
func dropCorners() {
	came := ui.NewAnimated(0, ui.Animation{Duration: dropCome, Ease: ui.Linear})
	came.Set(1)
	box := ui.Box().Key("drop-corners").IgnoreInput(true).Style(s.Position(s.Absolute), s.Left(-dropRoom), s.Right(-dropRoom), s.Top(-dropRoom), s.Bottom(-dropRoom))
	box.Draw(func(p *ui.Painter, r ui.Rect) {
		at := float64(came.Peek())
		drawSquares(p, r, dropSquares(r, ease(at, 0, 1)), ease(at, 0, dropSeen))
	})
	repaints(box, came)
}

// dropSquares are the squares u of the way from outside to the corners of the
// composer, which stands dropRoom inside of r.
func dropSquares(r ui.Rect, u float64) []square {
	in := dropRoom + lerp(-dropFrom, dropRest, u)
	right, bottom := float64(r.W)-in, float64(r.H)-in
	return []square{
		{in, in, dropSide, dropInk, dropBlue}, {right, in, dropSide, dropInk, dropBlue},
		{in, bottom, dropSide, dropInk, dropBlue}, {right, bottom, dropSide, dropInk, dropBlue},
	}
}
