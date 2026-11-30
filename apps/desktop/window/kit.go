package window

import "github.com/egoist/mygo/ui"

// The sizes of the small parts every view is built from, in points.
const (
	// iconSize is the size of an icon in a button or a row.
	iconSize = 15
	// gapTight and gapLoose are the room between an icon and its label, and
	// between two controls of a bar.
	gapTight = 6
	gapLoose = 8
	// padControl is the room left and right of a button's label.
	padControl = 9
)

// iconButton builds a square button that holds one icon. label names it for
// a screen reader and for its tooltip.
func (a *App) iconButton(c *ui.Context, key string, svg *ui.SVG, label string) ui.Element {
	b := ui.ButtonBase(c.Key(key)).Size(controlHeight, controlHeight).Radius(radiusControl).Center().
		TextColor(a.look.text2).Label(label).Tooltip(label)
	if b.Hovered() {
		b.Background(a.look.fill)
	}
	b.Children(func() { ui.Icon(c, svg).Size(iconSize, iconSize) })
	return b
}

// textButton builds a button with no ground until the pointer is on it: a
// label, with an icon before it or after it when one is given.
func (a *App) textButton(c *ui.Context, key, label string, before, after *ui.SVG) ui.Element {
	b := ui.ButtonBase(c.Key(key)).Height(controlHeight).PaddingX(padControl).Radius(radiusControl).
		TextColor(a.look.text2).FontSize(sizeUI)
	if b.Hovered() {
		b.Background(a.look.fill)
	}
	b.Children(func() {
		ui.Row(c).Gap(gapTight).Children(func() {
			if before != nil {
				ui.Icon(c, before).Size(iconSize, iconSize)
			}
			ui.Text(c, label).SingleLine()
			if after != nil {
				ui.Icon(c, after).Size(iconSize-3, iconSize-3).TextColor(a.look.muted)
			}
		})
	})
	return b
}

// block builds a filled, rounded column: the look of every block of the
// conversation's dock. It has no border.
func (a *App) block(c *ui.Context) ui.Element {
	return ui.Column(c).Background(a.look.fill).Radius(radiusBlock)
}

// floating shapes a panel that floats over the window: the raised ground, a
// hairline around it, a light on its upper edge and a soft shadow far under
// it.
func (a *App) floating(panel ui.Element, radius float32) ui.Element {
	return panel.Background(a.look.raised).Radius(radius).
		Shadow(0, 0, 0, hairline, a.look.line2).
		InsetShadow(0, 1, 0, 0, a.look.glint).
		Shadow(0, shadowDrop, shadowBlur, shadowSpread, a.look.shadow)
}

// The shadow of a floating panel: a hairline ring and one long, soft drop.
const (
	hairline     = 0.5
	shadowDrop   = 12
	shadowBlur   = 30
	shadowSpread = -12
)

// label builds one line of secondary text in the size of a caption.
func (a *App) label(c *ui.Context, text string) ui.Element {
	return ui.Text(c, text).FontSize(sizeCaption).TextColor(a.look.muted).SingleLine()
}
