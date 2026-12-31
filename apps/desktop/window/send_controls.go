package window

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// sendWays are the ways to send a message while a Run goes, with the keys
// of each. The first is what the button beside their menu does.
var sendWays = []struct {
	kind, label string
	action      shortcutID
}{
	{contract.MessageSteer, "Send at the next step", shortcutSend},
	{contract.MessageFollowUp, "Send when the task ends", shortcutFollowUp},
	{contract.MessageInterrupt, "Interrupt and send", shortcutInterrupt},
}

// runControls keeps Stop at the right edge throughout a Run. A draft
// adds the ways to send on its left without moving the stop target.
func (c *composerView) runControls(size ui.Reader[ui.Size]) {
	empty := c.a.draft.blank
	typed := func() bool { return !empty() }
	ui.Show(c.a.convs.running, func() {
		ui.Row().Style(s.NoShrink(true), s.Gap(gapLoose+2)).Children(func() {
			ui.Show(typed, func() { c.nextStepButton(size) })
			c.stopButton()
		})
	}, func() {
		round("send", iconArrowUp, "Send").Disabled(empty).Style(s.When(typed, solidLook)).OnClick(func() {
			c.a.send(contract.MessageSteer)
		})
	})
}

// stopButton builds the button that stops the Run.
func (c *composerView) stopButton() {
	round("stop", iconStop, "Stop").Disabled(c.a.convs.stopping).Tooltip(func() string {
		if c.a.convs.stopping() {
			return "Stopping…"
		}
		return "Stop"
	}).Style(s.Disabled(s.Opacity(alphaMuted))).OnClick(c.a.abort)
}

// The opacities of a half of the split button under the pointer and as it is
// pressed: each half answers for itself.
const (
	sendHover   = 0.8
	sendPressed = 0.6
)

// sendAction is the look of a half of the split button.
var sendAction = s.Of(s.TextColor(colors.onSolid), s.Hover(s.Opacity(sendHover)), s.Pressed(s.Opacity(sendPressed)))

// nextStepButton names when Enter takes effect. The chevron opens the
// menu without sending the message.
func (c *composerView) nextStepButton(size ui.Reader[ui.Size]) {
	ui.Row().Style(s.Radius(sendSize/2), s.Background(colors.solid)).Children(func() {
		const dividerAlpha = 0.28
		next := sendWays[0]
		ui.ButtonBase().Key("send").Label(next.label).Tooltip(next.label).
			Style(s.Height(sendSize), s.Padding(0, padControl, 0, padControl+gapTight/2), sendAction).
			OnClick(func() { c.a.send(next.kind) }).Children(func() {
			ui.Row().Style(s.Gap(gapTight)).Children(func() {
				ui.Show(func() bool { return size.Get().Width > hideSendArrowAt }, func() {
					iconIn(iconArrowUp, colors.onSolid, iconSize)
				})
				ui.Text("Next step").Style(s.FontSize(sizeUI), s.FontWeight(weightMedium), s.SingleLine(true))
			})
		})
		ui.Box().Style(s.Width(1), s.Height(iconSize), s.Background(colors.onSolid.Alpha(dividerAlpha)))
		c.sendMenu()
	})
}

// sendMenu builds the menu of the ways to send a message while a Run goes.
// Its first way takes the focus as the menu shows.
func (c *composerView) sendMenu() {
	closeWithButton(c.sendOpen)
	b := iconButtonOf("send-mode", iconChevronDown, "Ways to send", sendSize, iconSize-2).
		Style(sendAction, s.When(c.sendOpen, s.Background(colors.onSolid.Alpha(alphaLineStrong)))).
		OnClick(func() { c.sendOpen.Set(!c.sendOpen.Peek()) })
	c.a.popups.popover(b, c.sendOpen, func(panel ui.Element) {
		floating(panel, radiusPanel).Style(s.Margin(panelGap, 0), s.Padding(panelPad), s.Width(sendMenuWidth), panelMotion).
			FocusGroup(ui.Vertical)
		for i, way := range sendWays {
			line := menuLine("way-"+way.kind, way.label, strings.Join(c.a.prefs.keys[way.action].caps(), ""))
			if i == 0 {
				line.AutoFocus()
			}
			line.OnClick(func() {
				c.sendOpen.Set(false)
				c.a.send(way.kind)
			})
		}
	})
}
