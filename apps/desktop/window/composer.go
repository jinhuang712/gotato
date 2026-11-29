package window

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/apps/desktop/contract"
)

// The sizes of the dock and the composer, in points.
const (
	// dockPad is the room left and right of the dock, and dockFoot the room
	// under it.
	dockPad  = 24
	dockFoot = 12
	// composerLines is the most lines the composer grows to.
	composerLines = 8
	// composerPadTop, composerPadSide and composerPadFoot are the room
	// inside the composer.
	composerPadTop  = 14
	composerPadSide = 16
	composerPadFoot = 10
	// sendSize is the size of the round Send and Stop buttons.
	sendSize = 28
	// sendMenuWidth is the width of the menu of ways to send.
	sendMenuWidth = 250
)

// dock builds what stays under the conversation, in the reading column: the
// blocks over the composer, the composer, and under it the folder the
// conversation works in.
func (a *App) dock(c *ui.Context, cv *conversation) {
	ui.Row(c).Shrink(0).Justify(ui.Center).Padding(0, dockPad, dockFoot, dockPad).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).MaxWidth(columnWidth).Gap(gapLoose).Children(func() {
			a.dockBlocks(c, cv)
			a.composerCard(c, cv)
			ui.Row(c).PaddingX(composerPadSide - padControl).Children(func() {
				folder := a.textButton(c, "workspace", a.short(a.workspaceOf(cv)), iconFolder, nil).TextColor(a.look.muted).
					FontSize(sizeCaption).Tooltip("The folder this conversation works in")
				if folder.Clicked() {
					a.pickWorkspace()
				}
			})
		})
	})
}

// workspaceOf is the folder a conversation works in: its Session's, or the
// one a new conversation will get.
func (a *App) workspaceOf(cv *conversation) string {
	if cv != nil {
		if s, ok := a.session(cv.id); ok && s.Workspace != "" {
			return s.Workspace
		}
	}
	return a.workspace
}

// composerCard builds the composer: the text the person types and, under
// it, the controls of a message.
func (a *App) composerCard(c *ui.Context, cv *conversation) {
	running := cv != nil && cv.state.Run().Running
	hint := "Ask for anything"
	switch {
	case running:
		hint = "Add to the Run: Enter queues a Steer"
	case cv != nil:
		hint = "Reply"
	}
	card := ui.Column(c).Padding(composerPadTop, composerPadSide-padControl, composerPadFoot, composerPadSide-padControl).Gap(gapLoose)
	a.floating(card, radiusComposer)
	card.Children(func() {
		ui.TextAreaBase(c.Key("composer"), &a.draft).Bind(&a.composer).Lines(1, composerLines).
			Placeholder(hint).FontSize(sizeBody).PaddingX(padControl).AutoFocus().OnTextKey(a.composerKey)
		ui.Row(c).Gap(gapTight / 2).Children(func() {
			a.iconButton(c, "attach", iconPlus, "Attach a file").Disabled(true).Opacity(alphaMuted)
			a.modelButton(c)
			a.contextRing(c, a.contextShare(cv))
			ui.Spacer(c)
			a.runControls(c, cv)
		})
	})
}

// contextShare is the share of the model's context window the last request
// filled.
func (a *App) contextShare(cv *conversation) float32 {
	if cv == nil {
		return 0
	}
	window := 0
	for _, m := range a.catalog.Models {
		if m.ID == a.model() {
			window = m.WindowTokens
		}
	}
	if window == 0 {
		return 0
	}
	return min(1, float32(cv.state.Context().TotalTokens)/float32(window))
}

// runControls builds the buttons at the composer's end. With no Run going
// there is one, Send. While a Run goes, Stop shows, and once the person
// typed, Send beside it with the menu of ways to send.
func (a *App) runControls(c *ui.Context, cv *conversation) {
	empty := strings.TrimSpace(a.draft) == ""
	if cv == nil || !cv.state.Run().Running {
		send := a.round(c, "send", iconUp, "Send").Disabled(empty)
		if !empty {
			a.solid(send)
		}
		if send.Clicked() {
			a.send(contract.MessageSteer)
		}
		return
	}
	stop := a.round(c, "stop", iconStop, "Stop the Run")
	if stop.Clicked() {
		a.abort()
	}
	if empty {
		a.solid(stop)
		return
	}
	a.sendMenu(c)
	if a.solid(a.round(c, "send", iconUp, "Queue a Steer")).Clicked() {
		a.send(contract.MessageSteer)
	}
}

// round builds a round button with one icon, in the quiet look of a
// secondary action.
func (a *App) round(c *ui.Context, key string, svg *ui.SVG, label string) ui.Element {
	b := ui.ButtonBase(c.Key(key)).Size(sendSize, sendSize).Radius(sendSize / 2).Center().Label(label).Tooltip(label).
		Background(a.look.fill2).TextColor(a.look.text2)
	b.Children(func() { ui.Icon(c, svg).Size(iconSize, iconSize) })
	return b
}

// solid gives a button the look of the primary action.
func (a *App) solid(b ui.Element) ui.Element {
	return b.Background(a.look.solid).TextColor(a.look.onSolid)
}

// sendMenu builds the menu of the ways to send a message while a Run goes.
func (a *App) sendMenu(c *ui.Context) {
	b := a.iconButton(c, "send-mode", iconDown, "Ways to send")
	if b.Clicked() {
		a.sendOpen = !a.sendOpen
	}
	ui.PopoverBase(c, b, &a.sendOpen, func(panel ui.Element) {
		a.floating(panel, radiusBlock).Margin(0, 0, panelGap, 0).Padding(panelPad).Width(sendMenuWidth)
		for _, way := range sendWays {
			if a.menuLine(c, "way-"+way.kind, way.label, way.note).Clicked() {
				a.sendOpen = false
				a.send(way.kind)
			}
		}
	})
}

// sendWays are the ways to send a message while a Run goes, with when each
// is taken.
var sendWays = []struct{ kind, label, note string }{
	{contract.MessageSteer, "Queue a Steer", "at the next Turn"},
	{contract.MessageFollowUp, "Queue a FollowUp", "after the Run"},
	{contract.MessageInterrupt, "Interrupt", "cut the model call"},
}

// menuLine builds one row of a menu: a label and a muted note after it.
func (a *App) menuLine(c *ui.Context, key, label, note string) ui.Element {
	row := ui.ButtonBase(c.Key(key)).Height(menuRow).PaddingX(menuPad).Radius(radiusControl - 2).
		FontSize(sizeUI).TextColor(a.look.text)
	if row.Hovered() {
		row.Background(a.look.fill)
	}
	row.Children(func() {
		ui.Row(c).FillWidth().Gap(gapLoose).Children(func() {
			ui.Text(c, label).SingleLine()
			ui.Text(c, note).SingleLine().TextColor(a.look.muted).FontSize(sizeCaption).Grow(1).MinWidth(0)
		})
	})
	return row
}

// composerKey sends the composer's text on Enter, as a FollowUp on
// Command+Enter and as an Interrupt on Option+period, and leaves every
// other key, Shift+Enter among them, to the composer. A key typed while an
// input method composes never reaches it.
func (a *App) composerKey(k ui.TextKey) bool {
	kind := ""
	switch {
	case k.Key == ui.KeyEnter && k.Mods == 0:
		kind = contract.MessageSteer
	case k.Key == ui.KeyEnter && k.Mods == ui.Cmd:
		kind = contract.MessageFollowUp
	case k.Key == ui.KeyPeriod && k.Mods == ui.Alt:
		kind = contract.MessageInterrupt
	default:
		return false
	}
	if text := k.Text(); strings.TrimSpace(text) != "" {
		k.SetText("")
		a.submit(kind, text)
	}
	return true
}
