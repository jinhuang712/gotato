package window

import (
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// effortWidth is the width of the menu of the efforts, in points.
const effortWidth = 170

// effortButton builds the control that names the effort of the next Run, and
// the menu that changes it. The menu lists only the efforts the model takes.
// A model that takes one effort shows it as words alone, since there is
// nothing to choose, and one that takes none shows nothing.
func (a *App) effortButton() {
	ui.Show(func() bool { return len(a.modelEfforts()) > 1 }, a.effortMenuButton, func() {
		ui.Show(func() bool { return len(a.modelEfforts()) == 1 }, a.effortWords)
	})
}

// effortMenuButton builds the button of the efforts and its menu.
func (a *App) effortMenuButton() {
	closeWithButton(a.effortOpen)
	b := footerButton("effort", a.effortOpen).Style(footerMotion).Tooltip("Effort")
	b.Children(a.effortLabel)
	b.OnClick(func() {
		a.effortOpen.Set(!a.effortOpen.Peek())
	})
	a.popover(b, a.effortOpen, func(panel ui.Element) {
		a.floating(panel, radiusPanel).Style(style.Margin(panelGap, 0), style.Padding(panelPad), style.Width(effortWidth), panelMotion).
			FocusGroup(ui.Vertical)
		ui.For(a.modelEfforts, func(e string) string { return e }, a.effortRow)
	})
}

// effortWords names the one effort a model takes where its button would
// stand, with no ground under the pointer.
func (a *App) effortWords() {
	ui.Box().Key("effort-words").Style(style.Height(controlHeight), style.Padding(0, padControl, 0, padControl), style.FontSize(sizeUI), style.Justify(style.Center), footerMotion).
		Tooltip("Effort").Children(a.effortLabel)
}

// effortLabel is the effort of the next Run, as a word, muted and leaning a
// little, so that it reads apart from the model's name beside it.
func (a *App) effortLabel() {
	ui.Text(func() string { return effortName(a.effort()) }).Style(style.TextColor(a.look.muted), style.Skew(effortLean, 0), style.SingleLine(true))
}

// effortLean is how far the effort's word leans to the right, in degrees.
// The font's italic leans further than the maintainer wanted.
const effortLean = -4

// footerMotion is how a control of the composer's footer comes and goes, as a
// model that takes efforts or none is picked: it fades, also with less
// motion asked for. It does not slide as the model's name before it takes
// another width, since the name takes it at once and a control sliding
// after it would cross it. footerSlide adds the slide to what stands after
// the effort, which moves into the room the effort leaves.
var (
	footerMotion = style.Of(
		style.Enter(style.Opacity(0)),
		style.Exit(style.Opacity(0)),
		ui.Animate(&ui.Transition{Animation: fadeMotion, Opacity: true, ExitDuration: footerLeaves}),
	)
	footerSlide = style.Of(
		style.Enter(style.Opacity(0)),
		style.Exit(style.Opacity(0)),
		ui.Animate(&ui.Transition{Animation: foldMotion, Opacity: true, Position: true, ExitDuration: footerLeaves}),
	)
)

// footerLeaves is how long a control of the footer takes to fade away.
const footerLeaves = 120 * time.Millisecond

// effortRow builds the row of one effort, which takes the focus as the menu
// opens while it is the effort in use. Picking it closes the menu.
func (a *App) effortRow(effort string) {
	inUse := func() bool { return a.effort() == effort }
	row := a.menuRow("effort-"+effort, effortName(effort), inUse)
	if ui.Untrack(inUse) {
		row.AutoFocus()
	}
	row.OnClick(func() {
		a.pickedEffort.Set(effort)
		a.effortOpen.Set(false)
	})
}
