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
	// composerLines is the most lines the composer grows to.
	composerLines = 8
	// composerLine is the height of a line to its text: it holds the box of a
	// file's mark.
	composerLine = 1.45
	// composerPadTop, composerPadSide and composerPadFoot are the room
	// inside the composer.
	composerPadTop  = 14
	composerPadSide = 16
	composerPadFoot = 10
	// sendSize is the size of the round Send and Stop buttons.
	sendSize = 30
	// sendMenuWidth is the width of the menu of ways to send.
	sendMenuWidth = 240
)

// dock builds what stays under the conversation, in the reading column: the
// blocks over the composer, the composer, and under it the folder picker of a
// new conversation. It is made once and follows the open conversation.
func (a *App) dock() {
	ui.Row().Style(s.NoShrink(true), s.Justify(s.Center), s.Padding(0, dockPad, dockFoot, dockPad)).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.MaxWidth(columnWidth), s.Gap(gapLoose)).Children(func() {
			a.dockBlocks()
			a.composerCard()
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
				a.textButtonOf("workspace", a.folder, iconFolder, nil).
					Style(s.TextColor(a.look.muted), s.FontSize(sizeCaption)).
					Tooltip("The folder this conversation works in").
					OnClick(a.pickWorkspace)
			})
		})
	})
}

// focusAfterPanels gives the focus back to the composer as a panel of the
// composer closes, however it closed: a pick, a click outside or Escape.
func (a *App) focusAfterPanels() {
	ui.Watch(func() bool { return a.modelOpen.Get() || a.sendOpen.Get() }, func(open, was bool) {
		if was && !open {
			a.focusComposer()
		}
	})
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
func (a *App) composerCard() {
	card := ui.Column().Style(s.Padding(composerPadTop, composerPadSide-padControl, composerPadFoot, composerPadSide-padControl), s.Gap(gapLoose))
	a.floating(card, radiusComposer)
	a.focusAfterPanels()
	card.Children(func() {
		ui.Show(a.goesBack, a.backLine)
		ui.Column().Key("draft").Children(func() {
			a.handedStrip()
			a.composer = ui.TextAreaBase(a.draft).Lines(1, composerLines).Placeholder(a.composerHint).OnTextKey(a.composerKey).
				OnPaste(a.pasteInto(ui.Current().Clipboard())).TextRanges(a.draftChips)
			a.composer.Key("composer").Style(chipFont, s.FontSize(sizeBody), s.LineHeight(composerLine), s.Padding(0, padControl, 0, padControl)).AutoFocus()
		})
		ui.Row().Style(s.Gap(gapTight / 2)).Children(func() {
			if a.cfg.PickFiles != nil {
				a.iconButton("attach", iconAttach, "Attach files").OnClick(a.AttachFiles)
			}
			a.modelButton()
			a.planLabel()
			// The card of the Context over the composer says what the ring does.
			ui.Show(func() bool { return a.conv() != nil && a.prefs.Get().card(cardContext).Place != placeComposer }, func() {
				a.contextRing(func() float32 { return a.contextShare(a.conv()) })
			})
			ui.Spacer()
			a.runControls()
		})
		a.dropHint()
	})
}

// contextShare is the share of the model's context window the last request
// filled. A binding that calls it follows the conversation's Events and the
// model.
func (a *App) contextShare(cv *conversation) float32 {
	if cv == nil {
		return 0
	}
	window := a.windowTokens()
	if window == 0 {
		return 0
	}
	return min(1, float32(cv.state().Context().TotalTokens)/float32(window))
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

// runControls builds the buttons at the composer's end. With no Run going
// there is one, Send. While a Run goes, Stop shows, and once the person
// typed, Send beside it with the menu of ways to send.
func (a *App) runControls() {
	empty := func() bool { return strings.TrimSpace(a.draft.Get()) == "" }
	typed := func() bool { return !empty() }
	ui.Show(a.running, func() {
		a.round("stop", iconStop, "Stop").Style(s.When(empty, solidLook)).OnClick(a.abort)
		ui.Show(typed, func() {
			a.sendMenu()
			a.solid(a.round("send", iconUp, "Send at the next step")).OnClick(func() {
				a.send(contract.MessageSteer)
			})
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

// sendMenu builds the menu of the ways to send a message while a Run goes.
// Its first way takes the focus as the menu shows.
func (a *App) sendMenu() {
	b := a.iconButton("send-mode", iconDown, "Ways to send").
		Style(s.When(a.sendOpen, s.Background(a.look.fill))).
		OnClick(func() { a.sendOpen.Set(!a.sendOpen.Peek()) })
	ui.PopoverBase(b, a.sendOpen, func(panel ui.Element) {
		a.floating(panel, radiusBlock).Style(s.Margin(panelGap, 0), s.Padding(panelPad), s.Width(sendMenuWidth), panelMotion).
			FocusGroup(ui.Vertical)
		for i, way := range sendWays {
			line := a.menuLine("way-"+way.kind, way.label, way.keys)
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
		Style(s.Height(menuRow), s.Padding(0, menuPad, 0, menuPad), s.Radius(radiusControl-2), s.FontSize(sizeUI), s.TextColor(a.look.text), rowGround).
		Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(gapLoose)).Children(func() {
				ui.Text(label).Style(s.SingleLine(true), s.Grow(1), s.MinWidth(0))
				ui.Text(note).Style(s.SingleLine(true), s.TextColor(a.look.muted), s.FontSize(sizeCaption))
			})
		})
}

// composerKey sends the composer's text on Enter and as a FollowUp on
// Command+Enter, jumps to the end of the conversation on Command+Down, treats
// the chip of a file as one character, and leaves every other key, Shift+Enter
// among them, to the composer. A key typed while an input method composes
// never reaches it.
func (a *App) composerKey(k ui.TextKey) bool {
	kind := ""
	switch {
	case k.Key == ui.KeyEnter && k.Mods == 0:
		kind = contract.MessageSteer
	case k.Key == ui.KeyEnter && k.Mods == ui.Cmd:
		kind = contract.MessageFollowUp
	case k.Key == ui.KeyDown && k.Mods == ui.Cmd:
		if cv := a.conv(); cv != nil {
			cv.scrollToEnd()
		}
		return false
	case k.Key == ui.KeyBackspace, k.Key == ui.KeyDelete, k.Key == ui.KeyLeft, k.Key == ui.KeyRight:
		return a.chipKey(k)
	default:
		return false
	}
	if text := k.Text(); strings.TrimSpace(text) != "" {
		k.SetText("")
		a.submit(kind, text)
	}
	return true
}
