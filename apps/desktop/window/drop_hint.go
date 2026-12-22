package window

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// dropHint says, while files are dragged over the window, that letting go
// attaches them: a small pill on the composer's upper edge and a thin ring
// around it. What the composer holds stays in view, and nothing moves.
func (h *handing) dropHint() {
	ui.Show(h.over, func() {
		ui.Box().Key("drop-ring").Style(filling, s.Radius(radiusComposer), s.Shadow(s.BoxShadow{Spread: dropRing, Color: h.a.look.muted, Inset: true}), dropMotion)
		ui.Row().Key("drop-hint").Style(s.Position(s.Absolute), s.Top(-dropPill/2), s.Left(0), s.Width(s.Fill), s.Justify(s.Center), pillUp).Children(func() {
			ui.Row().Style(s.Height(dropPill), s.Padding(0, dropPad), s.Radius(dropPill/2), s.Background(h.a.look.solid), s.TextColor(h.a.look.onSolid)).Children(func() {
				ui.Text("Drop to attach").Style(s.FontSize(sizeCaption), s.FontWeight(s.Weight(weightMedium)), s.SingleLine(true))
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
