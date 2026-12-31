package window

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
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
	// controls. The plan note yields first, then the provider, the send
	// arrow and finally the effort. The model tells in its tip what has no room.
	hidePlanAt       = 600
	hideProviderAt   = 480
	hideSendArrowAt  = 372
	hideEffortAt     = 318
	hideEffortIdleAt = 280
)

// composerView is the dock under the conversation: the composer, the controls
// of a message and the folder picker of a new conversation.
type composerView struct {
	// a is the App the composer belongs to.
	a *App
	// sendOpen says whether the menu of ways to send shows.
	sendOpen *ui.Signal[bool]
	// cardChrome tracks the composer card height excluding the draft field.
	cardChrome *ui.Signal[float32]
}

func newComposerView(a *App) composerView {
	return composerView{a: a, sendOpen: ui.NewSignal(false), cardChrome: ui.NewSignal(float32(0))}
}

// dock builds what stays under the conversation, in the reading column: the
// blocks over the composer, the composer, and under it the folder picker of a
// new conversation. It is made once and follows the open conversation.
func (c *composerView) dock() {
	dock := ui.Row().Style(s.NoShrink(true), s.Justify(s.Center), s.Padding(0, dockPad, dockFoot, dockPad))
	dock.Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.MaxWidth(columnWidth), s.Gap(gapLoose)).Children(func() {
			c.a.dockBlocks()
			// The composer stays built, with the draft it holds.
			c.composerCard(dock.Size()).Hidden(c.a.convs.locked)
			ui.Show(c.a.convs.locked, c.lockLine)
			c.followLock()
			c.folderPicker()
		})
	})
}

// folderPicker builds the button that picks the folder of a new conversation.
// As the conversation starts it closes to dockMore, which carries the composer
// down with the rest of the dock, and the folder stands in the header.
func (c *composerView) folderPicker() {
	shown := ui.AnimateTo(func() float32 {
		if c.a.convs.current() == nil {
			return 1
		}
		return 0
	}, foldMotion)
	box := ui.Box().Style(s.NoShrink(true), s.Padding(0, composerPadSide-padControl), s.Height(func() float32 { return dockMore + (controlHeight-dockMore)*shown.Get() }), s.Opacity(shown.Get))
	box.Children(func() {
		ui.Show(func() bool { return c.a.convs.current() == nil }, func() {
			ui.Row().Children(func() {
				c.a.spaces.placeButton()
			})
		})
	})
}

// focusAfterPanels gives the focus back to the composer as a panel of the
// composer closes, however it closed: a pick, a click outside or Escape.
func (c *composerView) focusAfterPanels() {
	ui.Watch(c.a.composerPanelOpen, func(open, was bool) {
		// A pick that opens the Workspace view leaves the focus to its field.
		if was && !open && c.a.panes.shown() != paneWorkspace {
			c.a.draft.focus()
		}
	})
}

// closeWithButton closes a menu as its button goes.
//
// [LIVENESS] a hidden menu must release Escape and return focus to the composer.
func closeWithButton(open *ui.Signal[bool]) {
	ui.OnCleanup(func() { open.Set(false) })
}

// startBelow is how much more of the free room of a new conversation is under the
// composer than over its line.
const startBelow = 1.5

// underDock builds the room under the dock: in a new conversation more of
// the pane's free room than over the composer, so that the composer sits a
// little over the middle, and none in a conversation. The room grows and
// shrinks as one turns into the other, which carries the composer.
func (c *composerView) underDock() {
	room := ui.AnimateTo(func() float32 {
		if c.a.convs.current() == nil {
			return startBelow
		}
		return 0
	}, foldMotion)
	ui.Box().Key("under-dock").Style(s.Grow(room.Get))
}

// workspaceOf is the folder a conversation works in: its Session's, or the
// one a new conversation will get. It is "" for none. A binding that calls it
// follows both.
func (a *App) workspaceOf(cv *conversation) string {
	if cv != nil {
		if info, ok := a.convs.session(cv.id); ok {
			return info.Workspace
		}
	}
	return a.workspace.Get()
}

// here is the folder the open conversation works in, or a new one will. A
// binding that calls it follows both.
func (a *App) here() string { return a.workspaceOf(a.convs.current()) }

// composerHint is the composer's placeholder: what the next message does in
// the open conversation.
func (c *composerView) composerHint() string {
	switch {
	case c.a.convs.running():
		return "Add a message"
	case c.a.convs.current() != nil:
		return "Reply"
	}
	return "Describe a task"
}

// composerCard builds the composer: the text the person types and, under
// it, the controls of a message.
func (c *composerView) composerCard(dock ui.Reader[ui.Size]) ui.Element {
	card := ui.Column().Style(s.Padding(composerPadTop, composerPadSide-padControl, composerPadFoot, composerPadSide-padControl), s.Gap(gapLoose))
	floating(card, radiusComposer)
	c.focusAfterPanels()
	c.a.drafts.watch(c.a.draft, &c.a.handing)
	size := card.Size()
	card.Children(func() {
		ui.Show(c.a.draft.goesBack, c.backLine)
		ui.Column().Key("draft").Children(func() {
			c.a.handing.handedStrip()
			ui.Row().Style(s.Align(s.Start)).Children(func() {
				ui.DynamicOn(c.a.draft.epoch.Get, func(epoch int) { c.draftField(dock, size, epoch) })
			})
		})
		c.trackChrome(size)
		c.composerFooter(size)
		c.a.handing.dropRing()
	})
	return card
}

// trackChrome records the composer card height excluding the draft field so
// stacked dock notices can size against the fixed composer chrome.
func (c *composerView) trackChrome(card ui.Reader[ui.Size]) {
	ui.Watch(func() float32 {
		c.a.draft.epoch.Get()
		if c.a.draft.field == nil {
			return 0
		}
		ch, fh := card.Get().Height, c.a.draft.field.Size().Get().Height
		if ch <= 0 {
			return 0
		}
		return max(0, ch-fh)
	}, func(chrome, _ float32) { c.cardChrome.Set(chrome) })
}

// composerFooter builds the bottom control strip of the composer card.
func (c *composerView) composerFooter(size ui.Reader[ui.Size]) {
	showProvider := func() bool {
		width := size.Get().Width
		return width == 0 || width > hideProviderAt
	}
	showEffort := func() bool {
		width := size.Get().Width
		if c.a.convs.running() {
			return width > hideEffortAt
		}
		return width == 0 || width > hideEffortIdleAt
	}
	showPlan := func() bool {
		return showProvider() && (!c.a.convs.running() || size.Get().Width >= hidePlanAt)
	}
	ui.Row().Style(s.Gap(gapTight / 2)).Children(func() {
		if c.a.cfg.PickFiles != nil {
			iconButton("attach", iconAttach, "Attach files").OnClick(c.a.AttachFiles)
		}
		c.a.picker.modelButton(showProvider, showPlan)
		ui.Show(showEffort, c.a.picker.effortButton)
		ui.Show(showPlan, c.a.models.planLabel)
		ui.Spacer()
		c.runControls(size)
	})
}

// draftField keeps the same editor, selection and undo history at both sizes.
func (c *composerView) draftField(dock, card ui.Reader[ui.Size], epoch int) {
	field := ui.TextAreaBase(c.a.draft.words).Lines(1, composerLines).Placeholder(c.composerHint).OnTextKey(c.a.handing.chipKey).
		OnPaste(c.a.handing.pasteInto(ui.Current().Clipboard())).TextRanges(c.a.handing.draftChips)
	field.Key("composer").Style(chipFont, s.FontSize(sizeBody), s.LineHeight(composerLine), s.Padding(0, padControl), s.Grow(1), s.MinWidth(0))
	field.OnKey(c.composerKey)
	c.a.draft.bindField(field, epoch)
	expanded := c.draftToggle()
	c.sizeDraft(dock, card, expanded)
}

// backLine builds the line at the top of the composer that says the next
// message takes the place of an earlier one, with the way out of it.
func (c *composerView) backLine() {
	ui.Row().Key("going-back").Style(s.Padding(0, 0, 0, padControl), s.Gap(gapLoose)).Children(func() {
		ui.Text(func() string {
			if c.a.draft.back.Get().edits {
				return "Editing an earlier message"
			}
			return "Rewinding to an earlier message"
		}).Style(s.FontSize(sizeCaption), s.TextColor(colors.text2), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
		textButton("stay-here", "Cancel", nil, nil).Style(s.FontSize(sizeCaption)).OnClick(func() {
			c.a.draft.stayHere()
			c.a.draft.focus()
		})
	})
}
