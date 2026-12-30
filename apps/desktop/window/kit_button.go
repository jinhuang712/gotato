package window

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The sizes of the buttons, in points.
const (
	// barHeight is the height of a button of the bar under a message and of one
	// at the end of a row, and stepIcon the size of the icon of the second.
	barHeight = 24
	stepIcon  = 14
	// stepInset is the room between the edge of a button at the end of a row and
	// its icon: moved out by so much, the icon ends where the text of the row does.
	stepInset = (barHeight - stepIcon) / 2
	// pillPad is the room left and right in a pill, and pillRise how far it rises
	// as it comes.
	pillPad  = padControl + 3
	pillRise = 6
	// switchWidth and switchHeight are the sizes of a switch, and switchInset the
	// room around its thumb.
	switchWidth  = 30
	switchHeight = 18
	switchInset  = 2
)

// ground is the ground of a button with none of its own: a fill under the
// pointer, and one step stronger while it presses. rowGround is the ground
// of a row of a panel, which is filled under the keyboard's focus too: the
// fill shows where the keyboard is, so the row draws no ring.
var (
	ground    = s.Of(s.Hover(s.Background(colors.fill)), s.Pressed(s.Background(colors.fill2)))
	rowGround = s.Of(s.Focused(s.Background(colors.fill)), ground)
)

// iconButton builds a square button that holds one icon. label names it for
// a screen reader and for its tooltip.
func iconButton(key string, svg *ui.SVG, label string) ui.Element {
	return iconButtonOf(key, svg, label, controlHeight, iconSize)
}

// iconButtonOf builds an iconButton of another height, with an icon of
// another size.
func iconButtonOf(key string, svg *ui.SVG, label string, height, icon float32) ui.Element {
	return iconButtonIn(ui.ButtonBase().Key(key), svg, label, height, icon)
}

// iconButtonIn makes the element b an iconButtonOf, as a menu's own button is.
func iconButtonIn(b ui.Element, svg *ui.SVG, label string, height, icon float32) ui.Element {
	return b.Label(label).Tooltip(label).
		Style(s.Width(controlHeight), s.Height(height), s.Radius(radiusControl), s.Align(s.Center), s.Justify(s.Center), s.TextColor(colors.text2), ground).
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
func moreButton(more ui.Element, label string, open ui.Reader[bool]) ui.Element {
	return iconButtonIn(more, iconMore, label, controlHeight, iconSize).Style(s.Dynamic(func() s.Attr {
		if open.Get() {
			return moreShown
		}
		return s.Attr{}
	}))
}

// barButton builds an iconButton of the bar's height.
func barButton(key string, svg *ui.SVG, label string) ui.Element {
	return iconButton(key, svg, label).Style(s.Width(barHeight), s.Height(barHeight), s.Radius(radiusControl-2))
}

// rowButton builds a button at the end of a row, as of a queued message or a
// task.
func rowButton(key string, svg *ui.SVG, label string) ui.Element {
	return iconButtonOf(key, svg, label, barHeight, stepIcon).Style(s.Width(barHeight), s.Radius(radiusControl-2), s.TextColor(colors.muted), s.Hover(s.TextColor(colors.text2)))
}

// textButton builds a button with no ground until the pointer is on it: a
// label, with an icon before it or after it when one is given.
func textButton(key, label string, before, after *ui.SVG) ui.Element {
	return textButtonOf(key, func() string { return label }, before, after)
}

// textButtonOf builds a textButton whose label follows what label reads.
func textButtonOf(key string, label func() string, before, after *ui.SVG) ui.Element {
	return ui.ButtonBase().Key(key).
		Style(s.Height(controlHeight), s.Padding(0, padControl, 0, padControl), s.Radius(radiusControl), s.TextColor(colors.text2), s.FontSize(sizeUI), ground).
		Children(func() {
			ui.Row().Style(s.Gap(gapTight)).Children(func() {
				if before != nil {
					ui.Icon(before).Style(s.Width(iconSize), s.Height(iconSize))
				}
				ui.Text(label).Style(s.SingleLine(true))
				if after != nil {
					ui.Icon(after).Style(s.Width(iconSmall), s.Height(iconSmall), s.TextColor(colors.muted))
				}
			})
		})
}

// connectButton builds the button that connects a provider, on a ground of
// its own.
func connectButton(key string, label func() string) ui.Element {
	return textButtonOf(key, label, nil, nil).Style(s.NoShrink(true), s.Background(colors.fill2))
}

// sideAction builds one action row of the sidebar: an icon and a label.
func sideAction[V ui.StringValue](key string, svg *ui.SVG, label V) ui.Element {
	return ui.ButtonBase().Key("side-"+key).
		Style(s.Height(rowHeight), s.Padding(0, rowPad, 0, rowPad), s.Radius(radiusControl), s.TextColor(colors.text2), s.FontSize(sizeUI), ground).
		Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(gapLoose)).Children(func() {
				ui.Icon(svg).Style(s.Width(iconSize), s.Height(iconSize))
				ui.Text(label).Style(s.SingleLine(true))
			})
		})
}

// round builds a round button with one icon, in the quiet look of a
// secondary action.
func round(key string, svg *ui.SVG, label string) ui.Element {
	return ui.ButtonBase().Key(key).Label(label).Tooltip(label).
		Style(s.Width(sendSize), s.Height(sendSize), s.Radius(sendSize/2), s.Align(s.Center), s.Justify(s.Center), s.Background(colors.fill2), s.TextColor(colors.text2)).
		Children(func() { ui.Icon(svg).Style(s.Width(iconSize), s.Height(iconSize)) })
}

// solidLook is the look of the primary action.
var solidLook = s.Of(s.Background(colors.solid), s.TextColor(colors.onSolid))

// solid gives a button the look of the primary action.
func solid(b ui.Element) ui.Element {
	return b.Style(solidLook)
}

// pill builds one of the pills.
func pill(key, label string, svg *ui.SVG) ui.Element {
	pill := ui.ButtonBase().Key(key).Label(label).
		Style(s.Height(controlHeight), s.Padding(0, pillPad, 0, pillPad), s.Margin(-(controlHeight+gapLoose), 0, 0, 0),
			s.FontSize(sizeCaption), s.TextColor(colors.text2), s.Gap(gapTight), pillMotion)
	floating(pill, controlHeight/2)
	return pill.Children(func() {
		ui.Icon(svg).Style(s.Width(iconSmall), s.Height(iconSmall))
		ui.Text(label).Style(s.SingleLine(true))
	})
}

// pillMotion is how a pill comes and goes: it fades,
// rising a little as it comes.
var pillMotion = s.Of(
	s.Enter(s.Opacity(0), s.Y(pillRise)),
	s.Exit(s.Opacity(0), s.Y(pillRise)),
	ui.Animate(&ui.Transition{Animation: foldMotion, Opacity: true, Pose: true}),
)

// onOff builds a switch in the window's ink: off is a quiet track with a
// muted thumb, and on a solid track with a thumb in the color of text on
// it, so that both states read in the light and in the dark appearance.
// label names it for a screen reader.
func onOff(key string, on *ui.Signal[bool], label string) ui.Element {
	return switchTrack(ui.SwitchBase(on).Key(key).Label(label), on)
}

// switchTrack draws the track of a switch and its thumb in track, which is the
// switch itself, or a part of a row that is one.
func switchTrack(track ui.Element, on *ui.Signal[bool]) ui.Element {
	pick := func(yes, no s.Color) func() s.Color {
		return func() s.Color {
			if on.Get() {
				return yes
			}
			return no
		}
	}
	side := float32(switchHeight - 2*switchInset)
	return track.
		Style(s.NoShrink(true), s.Width(switchWidth), s.Height(switchHeight), s.Radius(switchHeight/2), s.Padding(switchInset), s.Background(pick(colors.solid, colors.fill2))).
		Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Dynamic(func() s.Attr {
				if on.Get() {
					return s.Justify(s.End)
				}
				return s.Justify(s.Start)
			})).Children(func() {
				ui.Box().Style(s.Width(side), s.Height(side), s.Radius(side/2), s.Background(pick(colors.onSolid, colors.muted)))
			})
		})
}

// foldButton builds the line that opens and closes what lies under it.
func foldButton(key, label string, open *ui.Signal[bool]) ui.Element {
	return ui.ButtonBase().Key(key).Label(label).Expanded(open).
		Style(s.Justify(s.Start), s.Gap(gapTight), s.Radius(radiusControl), s.Cursor(s.CursorPointer), ground).
		OnClick(func() { open.Set(!open.Peek()) })
}

// foldMark builds the chevron of a line that opens what lies under it: down while
// that is open, and to the right while not.
func foldMark(open ui.Reader[bool], size float32) {
	ui.Show(open.Get, func() { iconIn(iconChevronDown, colors.muted, size) }, func() { iconIn(iconChevronRight, colors.muted, size) })
}

// openChevron builds the mark of a button that opens a panel: it points down
// while the panel is closed and up while it is open.
func openChevron(open *ui.Signal[bool]) {
	ui.Show(open.Get, func() { iconIn(iconChevronUp, colors.text2, trendFigureIcon) }, func() { iconIn(iconChevronDown, colors.text2, trendFigureIcon) })
}
