package window

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// runControls keeps Stop at the right edge throughout a Run. A draft
// adds the ways to send on its left without moving the stop target.
func (a *App) runControls(size ui.Reader[ui.Size]) {
	empty := func() bool { return strings.TrimSpace(a.draft.Get()) == "" }
	typed := func() bool { return !empty() }
	ui.Show(a.running, func() {
		ui.Row().Style(s.NoShrink(true), s.Gap(gapLoose+2)).Children(func() {
			ui.Show(typed, func() { a.nextStepButton(size) })
			a.round("stop", iconStop, "Stop").OnClick(a.abort)
		})
	}, func() {
		a.round("send", iconUp, "Send").Disabled(empty).Style(s.When(typed, solidLook)).OnClick(func() {
			a.send(contract.MessageSteer)
		})
	})
}

// Each half of the split button responds to the pointer independently.
const (
	sendHover   = 0.8
	sendPressed = 0.6
)

var sendAction = s.Of(s.TextColor(colors.onSolid), s.Hover(s.Opacity(sendHover)), s.Pressed(s.Opacity(sendPressed)))

// nextStepButton names when Enter takes effect. The chevron opens the
// menu without sending the message.
func (a *App) nextStepButton(size ui.Reader[ui.Size]) {
	ui.Row().Style(s.Radius(sendSize/2), s.Background(a.look.solid)).Children(func() {
		const dividerAlpha = 0.28
		const label = "Send at the next step"
		ui.ButtonBase().Key("send").Label(label).Tooltip(label).
			Style(s.Height(sendSize), s.Padding(0, padControl, 0, padControl+gapTight/2), sendAction).
			OnClick(func() { a.send(contract.MessageSteer) }).Children(func() {
			ui.Row().Style(s.Gap(gapTight)).Children(func() {
				ui.Show(func() bool { return size.Get().Width > hideSendArrowAt }, func() {
					a.mark(iconUp, a.look.onSolid, iconSize)
				})
				ui.Text("Next step").Style(s.FontSize(sizeUI), s.FontWeight(s.Weight(weightMedium)), s.SingleLine(true))
			})
		})
		ui.Box().Style(s.Width(1), s.Height(iconSize), s.Background(a.look.onSolid.Alpha(dividerAlpha)))
		a.sendMenu()
	})
}

// sendMenu builds the menu of the ways to send a message while a Run goes.
// Its first way takes the focus as the menu shows.
func (a *App) sendMenu() {
	closeWithButton(a.sendOpen)
	b := a.iconButtonOf("send-mode", iconDown, "Ways to send", sendSize, iconSize-2).
		Style(sendAction, s.When(a.sendOpen, s.Background(a.look.onSolid.Alpha(alphaLineStrong)))).
		OnClick(func() { a.sendOpen.Set(!a.sendOpen.Peek()) })
	a.popover(b, a.sendOpen, func(panel ui.Element) {
		a.floating(panel, radiusPanel).Style(s.Margin(panelGap, 0), s.Padding(panelPad), s.Width(sendMenuWidth), panelMotion).
			FocusGroup(ui.Vertical)
		for i, way := range sendWays {
			line := a.menuLine("way-"+way.kind, way.label, strings.Join(a.keys[way.action].caps(), ""))
			if i == 0 {
				line.AutoFocus()
			}
			line.OnClick(func() {
				a.sendOpen.Set(false)
				a.send(way.kind)
			})
		}
	})
}
