package window

import (
	"time"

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
func (a *App) iconButton(c *ui.Context, key string, svg *ui.SVG, label string) ui.Element {
	b := ui.ButtonBase(c.Key(key)).Size(controlHeight, controlHeight).Radius(radiusControl).Center().
		TextColor(a.look.text2).Label(label).Tooltip(label)
	a.ground(b)
	b.Children(func() { ui.Icon(c, svg).Size(iconSize, iconSize) })
	return b
}

// textButton builds a button with no ground until the pointer is on it: a
// label, with an icon before it or after it when one is given.
func (a *App) textButton(c *ui.Context, key, label string, before, after *ui.SVG) ui.Element {
	b := ui.ButtonBase(c.Key(key)).Height(controlHeight).PaddingX(padControl).Radius(radiusControl).
		TextColor(a.look.text2).FontSize(sizeUI)
	a.ground(b)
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

// ground gives a button with no ground of its own the ground of where the
// pointer is: a fill under the pointer, and one step stronger while it
// presses. It reports whether it gave one.
func (a *App) ground(b ui.Element) bool {
	switch {
	case b.Pressed():
		b.Background(a.look.fill2)
	case b.Hovered():
		b.Background(a.look.fill)
	default:
		return false
	}
	return true
}

// rowGround gives a row of a panel its ground: a fill under the pointer or
// the keyboard's focus, and one step stronger while it presses. The fill
// shows where the keyboard is, so the row draws no ring.
func (a *App) rowGround(row ui.Element) {
	if !a.ground(row) && row.Focused() {
		row.Background(a.look.fill)
	}
}

// foldTime is how long a fold takes to open or to close.
const foldTime = 200 * time.Millisecond

// folding is one fold: key names it among its siblings and in cv.open,
// open says whether it is open, and cv, when not nil, is the conversation
// whose place holds while a fold the person turned moves.
type folding struct {
	key  string
	open bool
	cv   *conversation
}

// fold builds what opens and closes under a line: head builds the line,
// told how far the fold is open, from 0 to 1, to turn its chevron; body
// builds what the fold holds, which grows into view as it opens and
// shrinks away as it closes.
func (a *App) fold(c *ui.Context, f folding, head func(turn float32), body func()) {
	key, cv := f.key, f.cv
	target := float32(0)
	if f.open {
		target = 1
	}
	col := ui.Column(c.Key("unfold-" + key))
	shown := col.AnimateWith("open", target, foldTime, ui.EaseOut)
	col.Children(func() {
		head(shown)
		if shown == 0 {
			return
		}
		clip := ui.Column(c).Shrink(0)
		var inner ui.Element
		clip.Children(func() {
			inner = ui.Column(c).Shrink(0).Padding(gapTight, 0, 0, 0).Children(body)
		})
		if shown < 1 {
			clip.ClipY().Height(shown * inner.Bounds().H)
		}
	})
	if cv == nil || !cv.held[key] {
		return
	}
	if shown == target {
		delete(cv.held, key)
		return
	}
	// [IMPORTANT] a fold the person turned keeps the line they clicked
	// under the pointer: without it a list that follows its end slides as
	// the fold grows.
	cv.list.HoldPlace()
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
func (a *App) onOff(c *ui.Context, key string, on *bool, label string) ui.Element {
	track, thumb := a.look.fill2, a.look.muted
	if *on {
		track, thumb = a.look.solid, a.look.onSolid
	}
	side := float32(switchHeight - 2*switchInset)
	s := ui.SwitchBase(c.Key(key), on).Label(label).Shrink(0).Size(switchWidth, switchHeight).
		Radius(switchHeight / 2).Padding(switchInset).Background(track)
	s.Children(func() {
		ui.Row(c).Fill().Children(func() {
			if *on {
				ui.Spacer(c)
			}
			ui.Box(c).Size(side, side).Radius(side / 2).Background(thumb)
		})
	})
	return s
}
