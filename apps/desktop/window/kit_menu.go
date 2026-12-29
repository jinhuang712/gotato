package window

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The sizes of a panel that floats over the window, in points.
const (
	// panelPad is the room inside a panel, and panelGap keeps it apart from the
	// control it opens from.
	panelPad = 6
	panelGap = 8
	// menuRow is the height of one row of a panel, and menuPad the room left and
	// right of it.
	menuRow = 30
	menuPad = 10
)

// menuRowOf builds one row of a panel, which parts fills from its start.
func menuRowOf(key string, parts func()) ui.Element {
	return menuRowIn(ui.ButtonBase().Key(key), parts)
}

// menuRowIn makes the element row a row of a panel, as a switch is whose whole row
// turns it.
func menuRowIn(row ui.Element, parts func()) ui.Element {
	return row.FocusRing(false).
		Style(s.Height(menuRow), s.Padding(0, menuPad, 0, menuPad), s.Radius(radiusPick), s.FontSize(sizeUI), s.TextColor(colors.text), rowGround).
		Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(gapLoose), s.Align(s.Center)).Children(parts)
		})
}

// menuChoice builds one row of a panel: a label, with a check mark at its end
// while marked, when marked is given.
func menuChoice(key, label string, marked func() bool) ui.Element {
	return menuRowOf(key, func() {
		menuLabel(label)
		if marked != nil {
			ui.Show(marked, func() { iconIn(iconCheck, colors.text2, iconSize) })
		}
	})
}

// menuLine builds one row of a menu: a label, and a muted note at its end.
func menuLine(key, label, note string) ui.Element {
	return menuRowOf(key, func() {
		menuLabel(label)
		ui.Text(note).Style(s.SingleLine(true), s.TextColor(colors.muted), s.FontSize(sizeCaption))
	})
}

// menuLabel builds the label of a row, which takes the room the rest leaves.
func menuLabel(label string) {
	ui.Text(label).Style(s.SingleLine(true), s.Grow(1), s.MinWidth(0))
}

// providerLabel names a provider over its models, with over points of room
// over the name: a group after the models of another provider stands apart
// from them.
func providerLabel(name string, over float32) {
	label(name).Key("provider-" + name).Style(s.Padding(over, menuPad, panelPad/2, menuPad))
}

// panelRoom builds the room between two groups of a panel's rows, which no line
// parts.
func panelRoom() {
	ui.Box().Style(s.Height(2*panelPad), s.NoShrink(true))
}

// panelMotion is how a panel opens from its button and closes back into
// it: it fades in as it comes a little way out of the button, and fades
// out the way it came, a little faster.
var panelMotion = s.Of(
	ui.Animate(&ui.Transition{
		Animation:    ui.Animation{Duration: panelTime, Ease: ui.EaseOut},
		ExitDuration: panelExitTime,
		Flip:         true,
		Colors:       true, Opacity: true, Radius: true, Shadow: true, Pose: true, Position: true, Size: true,
	}),
	s.Enter(s.Opacity(0), s.Y(-panelRise), s.Scale(panelScale)),
	s.Exit(s.Opacity(0), s.Y(-panelRise), s.Scale(panelScale)),
)

// How a panel opens: over panelTime, from panelRise points nearer its
// button and at panelScale of its size; it closes over panelExitTime.
const (
	panelTime     = 160 * time.Millisecond
	panelExitTime = 110 * time.Millisecond
	panelRise     = 6
	panelScale    = 0.98
)
