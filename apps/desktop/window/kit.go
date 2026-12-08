package window

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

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
func (a *App) iconButton(key string, svg *ui.SVG, label string) ui.Element {
	return a.iconButtonOf(key, svg, label, controlHeight, iconSize)
}

// iconButtonOf builds an iconButton of another height, with an icon of
// another size.
func (a *App) iconButtonOf(key string, svg *ui.SVG, label string, height, icon float32) ui.Element {
	return a.iconButtonIn(ui.ButtonBase().Key(key), svg, label, height, icon)
}

// iconButtonIn makes the element b an iconButtonOf, as a menu's own button is.
func (a *App) iconButtonIn(b ui.Element, svg *ui.SVG, label string, height, icon float32) ui.Element {
	return b.Label(label).Tooltip(label).
		Style(s.Width(controlHeight), s.Height(height), s.Radius(radiusControl), s.Align(s.Center), s.Justify(s.Center), s.TextColor(a.look.text2), ground).
		Children(func() { ui.Icon(svg).Style(s.Width(icon), s.Height(icon)) })
}

// textButton builds a button with no ground until the pointer is on it: a
// label, with an icon before it or after it when one is given.
func (a *App) textButton(key, label string, before, after *ui.SVG) ui.Element {
	return a.textButtonOf(key, func() string { return label }, before, after)
}

// textButtonOf builds a textButton whose label follows what label reads.
func (a *App) textButtonOf(key string, label func() string, before, after *ui.SVG) ui.Element {
	return ui.ButtonBase().Key(key).
		Style(s.Height(controlHeight), s.Padding(0, padControl, 0, padControl), s.Radius(radiusControl), s.TextColor(a.look.text2), s.FontSize(sizeUI), ground).
		Children(func() {
			ui.Row().Style(s.Gap(gapTight)).Children(func() {
				if before != nil {
					ui.Icon(before).Style(s.Width(iconSize), s.Height(iconSize))
				}
				ui.Text(label).Style(s.SingleLine(true))
				if after != nil {
					ui.Icon(after).Style(s.Width(iconSize-3), s.Height(iconSize-3), s.TextColor(a.look.muted))
				}
			})
		})
}

// block builds a filled, rounded column: the look of every block of the
// conversation's dock. It has no border.
func (a *App) block() ui.Element {
	return ui.Column().Style(s.Background(a.look.fill), s.Radius(radiusBlock))
}

// floating shapes a panel that floats over the window: the raised ground, a
// hairline around it, a light on its upper edge and a soft shadow far under
// it.
func (a *App) floating(panel ui.Element, radius float32) ui.Element {
	return panel.Style(s.Background(a.look.raised), s.Radius(radius), floatShadow)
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

// label builds one line of secondary text in the size of a caption.
func (a *App) label(text string) ui.Element {
	return a.labelOf(func() string { return text })
}

// labelOf builds a label whose text follows what text reads.
func (a *App) labelOf(text func() string) ui.Element {
	return ui.Text(text).Style(s.FontSize(sizeCaption), s.TextColor(a.look.muted), s.SingleLine(true))
}

// ground is the ground of a button with none of its own: a fill under the
// pointer, and one step stronger while it presses. rowGround is the ground
// of a row of a panel, which is filled under the keyboard's focus too: the
// fill shows where the keyboard is, so the row draws no ring.
var (
	ground    = s.Of(s.Hover(s.Background(colors.fill)), s.Pressed(s.Background(colors.fill2)))
	rowGround = s.Of(s.Focused(s.Background(colors.fill)), ground)
)

// foldTime is how long a fold takes to open or to close, and fadeTime how
// long a fade in place takes.
const (
	foldTime = 200 * time.Millisecond
	fadeTime = 160 * time.Millisecond
)

// folding is one fold: key names it among its siblings, open says whether
// it is open, which the fold follows, and cv is the conversation whose place
// holds while a fold the person turned moves.
type folding struct {
	key  string
	open func() bool
	cv   *conversation
}

// fold builds what opens and closes under a line: head builds the line,
// given how far the fold is open, from 0 to 1, to turn its chevron; body
// builds what the fold holds, which grows into view as it opens and
// shrinks away as it closes. body runs each time the fold starts to open.
func (a *App) fold(f folding, head func(shown *ui.Animated), body func()) {
	shown := ui.AnimateTo(func() float32 {
		if f.open() {
			return 1
		}
		return 0
	}, foldMotion)
	ui.Column().Key("unfold-" + f.key).Children(func() {
		head(shown)
		ui.Show(func() bool { return shown.Get() > 0 }, func() {
			var inner ui.Element
			clip := ui.Column().Style(s.NoShrink(true)).Children(func() {
				inner = ui.Column().Style(s.NoShrink(true), s.Padding(gapTight, 0, 0, 0)).Children(body)
			})
			height := inner.Size()
			clip.Style(s.Dynamic(func() s.Attr {
				at := shown.Get()
				if at >= 1 {
					return s.Attr{}
				}
				return s.Of(s.Overflow(s.ClipY), s.Height(at*height.Get().Height))
			}))
		})
	})
	// [IMPORTANT] a fold the person turned keeps the line they clicked
	// under the pointer: without it a list that follows its end slides as
	// the fold grows.
	ui.Effect(func() {
		at, target := shown.Get(), shown.Target()
		switch {
		case !f.cv.held[f.key]:
		case at == target:
			delete(f.cv.held, f.key)
		default:
			f.cv.holdPlace()
		}
	})
}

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
func (a *App) onOff(key string, on *ui.Signal[bool], label string) ui.Element {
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
		Style(s.NoShrink(true), s.Width(switchWidth), s.Height(switchHeight), s.Radius(switchHeight/2), s.Padding(switchInset), s.Background(pick(a.look.solid, a.look.fill2))).
		Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Dynamic(func() s.Attr {
				if on.Get() {
					return s.Justify(s.End)
				}
				return s.Justify(s.Start)
			})).Children(func() {
				ui.Box().Style(s.Width(side), s.Height(side), s.Radius(side/2), s.Background(pick(a.look.onSolid, a.look.muted)))
			})
		})
}
