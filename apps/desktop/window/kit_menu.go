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
func (k *kit) menuRowOf(key string, parts func()) ui.Element {
	return ui.ButtonBase().Key(key).FocusRing(false).
		Style(s.Height(menuRow), s.Padding(0, menuPad, 0, menuPad), s.Radius(radiusPick), s.FontSize(sizeUI), s.TextColor(k.look.text), rowGround).
		Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(gapLoose), s.Align(s.Center)).Children(parts)
		})
}

// menuRow builds one row of a panel: a label, with a check mark at its end
// while marked, when marked is given.
func (k *kit) menuRow(key, label string, marked func() bool) ui.Element {
	return k.menuRowOf(key, func() {
		menuLabel(label)
		if marked != nil {
			ui.Show(marked, func() { k.mark(iconCheck, k.look.text2, iconSize) })
		}
	})
}

// menuLine builds one row of a menu: a label, and a muted note at its end.
func (k *kit) menuLine(key, label, note string) ui.Element {
	return k.menuRowOf(key, func() {
		menuLabel(label)
		ui.Text(note).Style(s.SingleLine(true), s.TextColor(k.look.muted), s.FontSize(sizeCaption))
	})
}

// menuLabel builds the label of a row, which takes the room the rest leaves.
func menuLabel(label string) {
	ui.Text(label).Style(s.SingleLine(true), s.Grow(1), s.MinWidth(0))
}

// providerLabel names a provider over its models, with over points of room
// over the name: a group after the models of another provider stands apart
// from them.
func (k *kit) providerLabel(name string, over float32) {
	k.label(name).Key("provider-" + name).Style(s.Padding(over, menuPad, panelPad/2, menuPad))
}

// panelRule builds the line between two groups of a panel's rows.
func (k *kit) panelRule() {
	ui.Box().Style(s.Height(1), s.Margin(panelPad, 0), s.Background(k.look.line))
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
