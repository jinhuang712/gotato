package window

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// dropRing draws a thin ring around the composer while files are dragged over the
// window. It leaves at once: one on its way out would keep its height while a drop
// changes that of the composer.
func (h *handing) dropRing() {
	ui.Show(h.over, func() {
		ui.Box().Key("drop-ring").Style(filling, s.Radius(radiusComposer), s.Shadow(s.BoxShadow{Spread: dropRingWidth, Color: colors.line2, Inset: true}), s.Enter(s.Opacity(0)), slotMotion)
	})
}

// dropSlot builds the place that files dragged over the window will land in, after
// the files the composer has. The first of them takes it as the person lets go, so
// that nothing moves then.
func (h *handing) dropSlot() {
	ui.Show(h.over, func() {
		slot := ui.Row().Key("drop-slot").IgnoreInput(true).Style(s.Height(tileHeight), s.NoShrink(true), s.Padding(0, slotEnd, 0, slotStart), s.Gap(slotGap), s.Radius(radiusControl), s.Background(colors.fill), s.TextColor(colors.text2),
			s.Enter(s.Opacity(0)), s.Exit(s.Opacity(0)), slotMotion)
		slot.Children(func() {
			iconIn(iconAttach, colors.text2, iconSize)
			ui.Text("Drop to attach").Style(s.FontSize(sizeUI), s.SingleLine(true))
		})
		slot.ScrollIntoView(ui.ScrollIntoViewOptions{NearestContainer: true})
	})
}

// The width of the ring, and in the slot the room before its icon, between the icon
// and the words, and after them, in points.
const (
	dropRingWidth = 1
	slotStart     = 10
	slotGap       = 8
	slotEnd       = 12
)

// slotLeaves is how long the slot takes to go: less than a file takes to come, so
// that its words are gone before the name of the file reads.
const slotLeaves = 50 * time.Millisecond

// slotMotion is how the ring and the slot come and go.
var slotMotion = ui.Animate(&ui.Transition{Animation: fadeMotion, Opacity: true, ExitDuration: slotLeaves})
