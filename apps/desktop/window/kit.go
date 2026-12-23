package window

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// kit builds the parts every view is made of. A part follows what it is given
// and the look alone, so none of them reads what the App holds. The App embeds
// one, and builds a part as its own.
//
// The buttons and blocks are in this file, and the rest in a file for each kind
// of part: kit_text.go, kit_scroll.go, kit_segment.go, kit_page.go,
// kit_settings.go and kit_motion.go.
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

// iconButton builds a square button that holds one icon. label names it for
// a screen reader and for its tooltip.
func (k *kit) iconButton(key string, svg *ui.SVG, label string) ui.Element {
	return k.iconButtonOf(key, svg, label, controlHeight, iconSize)
}

// iconButtonOf builds an iconButton of another height, with an icon of
// another size.
func (k *kit) iconButtonOf(key string, svg *ui.SVG, label string, height, icon float32) ui.Element {
	return k.iconButtonIn(ui.ButtonBase().Key(key), svg, label, height, icon)
}

// iconButtonIn makes the element b an iconButtonOf, as a menu's own button is.
func (k *kit) iconButtonIn(b ui.Element, svg *ui.SVG, label string, height, icon float32) ui.Element {
	return b.Label(label).Tooltip(label).
		Style(s.Width(controlHeight), s.Height(height), s.Radius(radiusControl), s.Align(s.Center), s.Justify(s.Center), s.TextColor(k.look.text2), ground).
		Children(func() { ui.Icon(svg).Style(s.Width(icon), s.Height(icon)) })
}

// iconMore is the icon of the button of a menu: three dots in a row.
var iconMore = icon(`<circle cx="3.5" cy="8" r=".9" fill="currentColor" stroke="none"/>` +
	`<circle cx="8" cy="8" r=".9" fill="currentColor" stroke="none"/><circle cx="12.5" cy="8" r=".9" fill="currentColor" stroke="none"/>`)

// moreShown is the ground of the button of a menu while its menu shows: filled,
// wherever the pointer is.
var moreShown = s.Of(s.Background(colors.fill), s.Hover(s.Background(colors.fill)), s.Pressed(s.Background(colors.fill)))

// moreButton lays out more, the button of a menu, as three dots with a label, filled
// while open says that its menu shows.
func (k *kit) moreButton(more ui.Element, label string, open ui.Reader[bool]) ui.Element {
	return k.iconButtonIn(more, iconMore, label, controlHeight, iconSize).Style(s.Dynamic(func() s.Attr {
		if open.Get() {
			return moreShown
		}
		return s.Attr{}
	}))
}

// barButton builds an iconButton of the bar's height.
func (k *kit) barButton(key string, svg *ui.SVG, label string) ui.Element {
	return k.iconButton(key, svg, label).Style(s.Width(barHeight), s.Height(barHeight), s.Radius(radiusControl-2))
}

// rowButton builds a button at the end of a row, as of a queued message or a
// task.
func (k *kit) rowButton(key string, svg *ui.SVG, label string) ui.Element {
	return k.iconButtonOf(key, svg, label, barHeight, stepIcon).Style(s.Width(barHeight), s.Radius(radiusControl-2), s.TextColor(k.look.muted), s.Hover(s.TextColor(k.look.text2)))
}

// textButton builds a button with no ground until the pointer is on it: a
// label, with an icon before it or after it when one is given.
func (k *kit) textButton(key, label string, before, after *ui.SVG) ui.Element {
	return k.textButtonOf(key, func() string { return label }, before, after)
}

// textButtonOf builds a textButton whose label follows what label reads.
func (k *kit) textButtonOf(key string, label func() string, before, after *ui.SVG) ui.Element {
	return ui.ButtonBase().Key(key).
		Style(s.Height(controlHeight), s.Padding(0, padControl, 0, padControl), s.Radius(radiusControl), s.TextColor(k.look.text2), s.FontSize(sizeUI), ground).
		Children(func() {
			ui.Row().Style(s.Gap(gapTight)).Children(func() {
				if before != nil {
					ui.Icon(before).Style(s.Width(iconSize), s.Height(iconSize))
				}
				ui.Text(label).Style(s.SingleLine(true))
				if after != nil {
					ui.Icon(after).Style(s.Width(iconSmall), s.Height(iconSmall), s.TextColor(k.look.muted))
				}
			})
		})
}

// sideAction builds one action row of the sidebar: an icon and a label.
func (k *kit) sideAction(key string, svg *ui.SVG, label string) ui.Element {
	return ui.ButtonBase().Key("side-"+key).
		Style(s.Height(rowHeight), s.Padding(0, rowPad, 0, rowPad), s.Radius(radiusControl), s.TextColor(k.look.text2), s.FontSize(sizeUI), ground).
		Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(gapLoose)).Children(func() {
				ui.Icon(svg).Style(s.Width(iconSize), s.Height(iconSize))
				ui.Text(label).Style(s.SingleLine(true))
			})
		})
}

// round builds a round button with one icon, in the quiet look of a
// secondary action.
func (k *kit) round(key string, svg *ui.SVG, label string) ui.Element {
	return ui.ButtonBase().Key(key).Label(label).Tooltip(label).
		Style(s.Width(sendSize), s.Height(sendSize), s.Radius(sendSize/2), s.Align(s.Center), s.Justify(s.Center), s.Background(k.look.fill2), s.TextColor(k.look.text2)).
		Children(func() { ui.Icon(svg).Style(s.Width(iconSize), s.Height(iconSize)) })
}

// solidLook is the look of the primary action.
var solidLook = s.Of(s.Background(colors.solid), s.TextColor(colors.onSolid))

// solid gives a button the look of the primary action.
func (*kit) solid(b ui.Element) ui.Element {
	return b.Style(solidLook)
}

// pillPad is the horizontal padding of a floating pill button, in points.
const pillPad = padControl + 3

// pill builds one of the pills.
func (k *kit) pill(key, label string, svg *ui.SVG) ui.Element {
	pill := ui.ButtonBase().Key(key).Label(label).Style(s.Height(controlHeight), s.Padding(0, pillPad, 0, pillPad), s.Radius(controlHeight/2), s.Margin(-(controlHeight+gapLoose), 0, 0, 0), s.FontSize(sizeCaption), s.TextColor(k.look.text2), s.Gap(gapTight), pillMotion)
	k.floating(pill, controlHeight/2)
	return pill.Children(func() {
		ui.Icon(svg).Style(s.Width(iconSmall), s.Height(iconSmall))
		ui.Text(label).Style(s.SingleLine(true))
	})
}

// ground is the ground of a button with none of its own: a fill under the
// pointer, and one step stronger while it presses. rowGround is the ground
// of a row of a panel, which is filled under the keyboard's focus too: the
// fill shows where the keyboard is, so the row draws no ring.
var (
	ground    = s.Of(s.Hover(s.Background(colors.fill)), s.Pressed(s.Background(colors.fill2)))
	rowGround = s.Of(s.Focused(s.Background(colors.fill)), ground)
)

// The sizes of a switch, in points.
const (
	switchWidth  = 30
	switchHeight = 18
	switchInset  = 2
)

// onOff builds a switch in the window's ink: off is a quiet track with a
// muted thumb, and on a solid track with a thumb in the color of text on
// it, so that both states read in the light and in the dark appearance.
// label names it for a screen reader.
func (k *kit) onOff(key string, on *ui.Signal[bool], label string) ui.Element {
	pick := func(yes, no s.Color) func() s.Color {
		return func() s.Color {
			if on.Get() {
				return yes
			}
			return no
		}
	}
	side := float32(switchHeight - 2*switchInset)
	return ui.SwitchBase(on).Key(key).Label(label).
		Style(s.NoShrink(true), s.Width(switchWidth), s.Height(switchHeight), s.Radius(switchHeight/2), s.Padding(switchInset), s.Background(pick(k.look.solid, k.look.fill2))).
		Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Dynamic(func() s.Attr {
				if on.Get() {
					return s.Justify(s.End)
				}
				return s.Justify(s.Start)
			})).Children(func() {
				ui.Box().Style(s.Width(side), s.Height(side), s.Radius(side/2), s.Background(pick(k.look.onSolid, k.look.muted)))
			})
		})
}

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

// panelRule builds the line between two groups of a panel's rows.
func (k *kit) panelRule() {
	ui.Box().Style(s.Height(1), s.Margin(panelPad, 0), s.Background(k.look.line))
}
