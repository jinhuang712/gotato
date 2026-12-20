package window

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// The sizes of the dock and the composer, in points.
const (
	// dockPad is the room left and right of the dock, and dockFoot the room
	// under it.
	dockPad  = 24
	dockFoot = 12
	// dockMore is the room under the composer of a conversation, over dockFoot.
	dockMore = 4
	// composerPadTop, composerPadSide and composerPadFoot are the room
	// inside the composer.
	composerPadTop  = 14
	composerPadSide = 16
	composerPadFoot = 10
	// sendSize is the height of the send controls and the diameter of Stop.
	sendSize = 30
	// sendMenuWidth is the width of the menu of ways to send.
	sendMenuWidth = 240

	// The composer widths at which the footer makes room for the send
	// controls, giving up the provider, the arrow and finally the effort.
	hideProviderAt  = 480
	hideSendArrowAt = 372
	hideEffortAt    = 318
)

// dock builds what stays under the conversation, in the reading column: the
// blocks over the composer, the composer, and under it the folder picker of a
// new conversation. It is made once and follows the open conversation.
func (a *App) dock() {
	dock := ui.Row().Style(s.NoShrink(true), s.Justify(s.Center), s.Padding(0, dockPad, dockFoot, dockPad))
	dock.Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.MaxWidth(columnWidth), s.Gap(gapLoose)).Children(func() {
			a.dockBlocks()
			a.composerCard(dock.Size())
			a.folderPicker()
		})
	})
}

// folderPicker builds the button that picks the folder of a new conversation.
// As the conversation starts it closes to dockMore, which carries the composer
// down with the rest of the dock, and the folder stands in the header.
func (a *App) folderPicker() {
	shown := ui.AnimateTo(func() float32 {
		if a.conv() == nil {
			return 1
		}
		return 0
	}, foldMotion)
	box := ui.Box().Style(s.NoShrink(true), s.Padding(0, composerPadSide-padControl), s.Height(func() float32 { return dockMore + (controlHeight-dockMore)*shown.Get() }), s.Opacity(shown.Get))
	box.Children(func() {
		ui.Show(func() bool { return a.conv() == nil }, func() {
			ui.Row().Children(func() {
				a.placeButton()
			})
		})
	})
}

// focusAfterPanels gives the focus back to the composer as a panel of the
// composer closes, however it closed: a pick, a click outside or Escape.
func (a *App) focusAfterPanels() {
	ui.Watch(a.composerPanelOpen, func(open, was bool) {
		// A pick that opens the Workspace view leaves the focus to its field.
		if was && !open && !a.showsWorkspace() {
			a.focusComposer()
		}
	})
}

// [LIVENESS] a hidden menu must release Escape and return focus to the composer.
func closeWithButton(open *ui.Signal[bool]) {
	ui.OnCleanup(func() { open.Set(false) })
}

// underDock builds the room under the dock: in a new conversation more of
// the pane's free room than over the composer, so that the composer sits a
// little over the middle, and none in a conversation. The room grows and
// shrinks as one turns into the other, which carries the composer.
func (a *App) underDock() {
	room := ui.AnimateTo(func() float32 {
		if a.conv() == nil {
			return startBelow
		}
		return 0
	}, foldMotion)
	ui.Box().Key("under-dock").Style(s.Grow(room.Get))
}

// workspaceOf is the folder a conversation works in: its Session's, or the
// one a new conversation will get. A binding that calls it follows both.
func (a *App) workspaceOf(cv *conversation) string {
	if cv != nil {
		if info, ok := a.session(cv.id); ok && info.Workspace != "" {
			return info.Workspace
		}
	}
	return a.workspace.Get()
}

// composerHint is the composer's placeholder: what the next message does in
// the open conversation.
func (a *App) composerHint() string {
	switch {
	case a.running():
		return "Add a message"
	case a.conv() != nil:
		return "Reply"
	}
	return "Describe a task"
}

// running reports whether a Run goes in the open conversation. A binding
// that calls it follows the conversation and its Events.
func (a *App) running() bool {
	cv := a.conv()
	return cv != nil && cv.state().Run().Running
}

// composerCard builds the composer: the text the person types and, under
// it, the controls of a message.
func (a *App) composerCard(dock ui.Reader[ui.Size]) {
	card := ui.Column().Style(s.Padding(composerPadTop, composerPadSide-padControl, composerPadFoot, composerPadSide-padControl), s.Gap(gapLoose))
	a.floating(card, radiusComposer)
	a.focusAfterPanels()
	size := card.Size()
	card.Children(func() {
		ui.Show(a.goesBack, a.backLine)
		ui.Column().Key("draft").Children(func() {
			a.handedStrip()
			ui.Row().Style(s.Align(s.Start)).Children(func() { a.draftField(dock, size) })
		})
		showProvider := func() bool { return !a.running() || size.Get().Width > hideProviderAt }
		ui.Row().Style(s.Gap(gapTight / 2)).Children(func() {
			if a.cfg.PickFiles != nil {
				a.iconButton("attach", iconAttach, "Attach files").OnClick(a.AttachFiles)
			}
			a.modelButton(showProvider)
			ui.Show(func() bool { return !a.running() || size.Get().Width > hideEffortAt }, a.effortButton)
			ui.Show(showProvider, a.planLabel)
			ui.Spacer()
			a.runControls(size)
		})
		a.dropHint()
	})
}

// draftField keeps the same editor, selection and undo history at both sizes.
func (a *App) draftField(dock, card ui.Reader[ui.Size]) {
	a.composer = ui.TextAreaBase(a.draft).Lines(1, composerLines).Placeholder(a.composerHint).OnTextKey(a.chipKey).
		OnPaste(a.pasteInto(ui.Current().Clipboard())).TextRanges(a.draftChips)
	a.composer.Key("composer").Style(chipFont, s.FontSize(sizeBody), s.LineHeight(composerLine), s.Padding(0, padControl), s.Grow(1), s.MinWidth(0)).AutoFocus()
	a.composer.OnKey(a.composerKey)
	expanded := a.draftToggle()
	a.sizeDraft(dock, card, expanded)
}

// windowTokens is the size of the context window of the model in use, or 0
// when the catalog does not say. A binding that calls it follows the
// catalog and the model.
func (a *App) windowTokens() int {
	for _, m := range a.catalog.Get().Models {
		if m.ID == a.model() {
			return m.WindowTokens
		}
	}
	return 0
}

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

// round builds a round button with one icon, in the quiet look of a
// secondary action.
func (a *App) round(key string, svg *ui.SVG, label string) ui.Element {
	return ui.ButtonBase().Key(key).Label(label).Tooltip(label).
		Style(s.Width(sendSize), s.Height(sendSize), s.Radius(sendSize/2), s.Align(s.Center), s.Justify(s.Center), s.Background(a.look.fill2), s.TextColor(a.look.text2)).
		Children(func() { ui.Icon(svg).Style(s.Width(iconSize), s.Height(iconSize)) })
}

// solidLook is the look of the primary action.
var solidLook = s.Of(s.Background(colors.solid), s.TextColor(colors.onSolid))

// solid gives a button the look of the primary action.
func (a *App) solid(b ui.Element) ui.Element {
	return b.Style(solidLook)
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

// menuLine builds one row of a menu: a label, and a muted note at its end.
func (a *App) menuLine(key, label, note string) ui.Element {
	return ui.ButtonBase().Key(key).FocusRing(false).
		Style(s.Height(menuRow), s.Padding(0, menuPad, 0, menuPad), s.Radius(radiusPick), s.FontSize(sizeUI), s.TextColor(a.look.text), rowGround).
		Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(gapLoose)).Children(func() {
				ui.Text(label).Style(s.SingleLine(true), s.Grow(1), s.MinWidth(0))
				ui.Text(note).Style(s.SingleLine(true), s.TextColor(a.look.muted), s.FontSize(sizeCaption))
			})
		})
}

// composerKey handles the configured keys before the text area, including
// Option chords that OnTextKey leaves to the input method.
func (a *App) composerKey(k ui.KeyEvent) bool {
	// [CONTRACT] Leave candidate selection to the IME and block the window's interrupt shortcut.
	if a.composer.Composing() {
		return a.keys["interrupt"].matches(k.Key, k.Mods)
	}
	enter := k.Key == ui.KeyEnter && k.Mods&^ui.Shift == 0
	kind := ""
	switch {
	case a.keys["send"].matches(k.Key, k.Mods):
		kind = contract.MessageSteer
	case a.keys["follow_up"].matches(k.Key, k.Mods):
		kind = contract.MessageFollowUp
	case a.keys["interrupt"].matches(k.Key, k.Mods) && a.stoppable():
		kind = contract.MessageInterrupt
	case a.keys["newline"].matches(k.Key, k.Mods):
		if enter {
			return false // The text area inserts a line break itself.
		}
		start, end := a.composer.TextSelection()
		a.composer.ReplaceText(start, end, "\n")
		return true
	case a.keys["jump_to_end"].matches(k.Key, k.Mods):
		if cv := a.conv(); cv != nil {
			cv.scrollToEnd()
		}
		return false
	default:
		// [CONTRACT] The text area must not add a newline for an unbound Enter or Shift+Enter.
		return enter
	}
	if strings.TrimSpace(a.draft.Peek()) != "" {
		a.send(kind)
	}
	return true
}
