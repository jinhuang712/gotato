package window

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// kit builds the parts every view is made of. A part follows what it is given
// and the look alone, so none of them reads what the App holds. The App embeds
// one, and builds a part as its own.
//
// Each file is named for what stands on the screen, with the sizes of its parts at
// its head: kit_button.go, kit_card.go, kit_chart.go, kit_menu.go, kit_page.go,
// kit_scroll.go, kit_segment.go, kit_settings.go, kit_table.go and kit_text.go.
// The grounds of all of them are here, and how they move is in kit_motion.go.
type kit struct {
	look *look
}

// The sizes of the small parts every view is built from, in points.
const (
	// iconSize is the size of an icon in a button or a row, and iconSmall that
	// of the icon after the label of a button and of the one in a pill.
	iconSize  = 15
	iconSmall = 12
	// gapTight and gapLoose are the room between an icon and its label, and
	// between two controls of a bar.
	gapTight = 6
	gapLoose = 8
	// padControl is the room left and right of a button's label.
	padControl = 9
)

// mark builds an icon of the given size in a color.
func (*kit) mark(svg *ui.SVG, ink s.Color, size float32) {
	ui.Icon(svg).Style(s.Width(size), s.Height(size), s.NoShrink(true), s.TextColor(ink))
}

// onItsRow hides a part until the pointer or the keyboard is in the row that is
// its group. It keeps its room, so nothing moves as it shows.
var onItsRow = s.Of(s.Opacity(0), s.GroupHover(s.Opacity(1)), s.GroupFocusWithin(s.Opacity(1)))

// block builds a filled, rounded column: the look of every block of the
// conversation's dock. It has no border.
func (k *kit) block() ui.Element {
	return ui.Column().Style(s.Background(k.look.fill), s.Radius(radiusBlock))
}

// floating shapes a panel that floats over the window: the raised ground, a
// hairline around it, a light on its upper edge and a soft shadow far under
// it.
func (k *kit) floating(panel ui.Element, radius float32) ui.Element {
	return panel.Style(s.Background(k.look.raised), s.Radius(radius), floatShadow)
}

// The shadow of a floating panel: a hairline ring and one long, soft drop.
const (
	hairline     = 0.5
	shadowDrop   = 12
	shadowBlur   = 30
	shadowSpread = -12
)

// floatShadow is the shadows of a floating panel: the hairline around it,
// the light on its upper edge, and the drop under it.
var floatShadow = s.Shadow(
	s.BoxShadow{Spread: hairline, Color: colors.line2},
	s.BoxShadow{Y: 1, Color: colors.glint, Inset: true},
	s.BoxShadow{Y: shadowDrop, Blur: shadowBlur, Spread: shadowSpread, Color: colors.shadow},
)

// divider builds the hairline between two panes. The panes share one
// ground, so the line alone parts them.
func (k *kit) divider() {
	ui.Box().Style(s.Width(1), s.NoShrink(true), s.Background(k.look.canvas)).Children(func() {
		ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(k.look.line))
	})
}
