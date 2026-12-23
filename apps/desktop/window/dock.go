package window

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// The sizes of the blocks over the composer, in points.
const (
	// blockHead is the height of a block's first line, blockPad the room
	// left and right inside it, and blockFoot the room under its last line.
	blockHead = 34
	blockPad  = 12
	blockFoot = 10
	// queueRow is the height of one queued message.
	queueRow = 26
	// noticePillIcon is the size of the icon inside centered pills and
	// compaction dividers.
	noticePillIcon = 12
	// noticePadY is the room over and under a line of text over the composer,
	// which makes it as high as one with a button.
	noticePadY = 13
)

// dockBlocks builds what sits over the composer: a banner when something is
// wrong, the way to connect a model while none is, a suggested size, the
// rules the Agent suggests, the cards that stand there, and the messages that wait. Each shows while it has
// something to show, in the open conversation.
func (a *App) dockBlocks() {
	a.banner()
	a.models.connectLine()
	a.dropped()
	a.givenBack()
	a.sizeHint()
	a.suggested.ruleCard()
	a.cards.cardsIn(placeComposer)
	a.queueBlock()
}

// lineStartFailed is the line over the composer while the Daemon is gone
// and a new one did not start.
const lineStartFailed = "The Daemon stopped and a new one did not start. Trying again."

// bannerLine is the one line over the composer that says what is wrong, and
// whether it is a problem of the last message, shown in red, or a state of
// the link, shown in gray.
type bannerLine struct {
	text string
	bad  bool
}

// banner builds the bannerLine over the composer while there is one. It
// blocks nothing.
func (a *App) banner() {
	a.lineBlock(ui.NewMemo(func() bannerLine { return a.bannerText(a.convs.current()) }))
}

// lineBlock builds a bannerLine as a block with its icon, while it has a text.
func (k *kit) lineBlock(line *ui.Memo[bannerLine]) {
	ui.Show(func() bool { return line.Get().text != "" }, func() {
		ui.Row().Style(s.Gap(gapLoose), s.Align(s.Start), s.Padding(noticePadY, blockPad), s.Radius(radiusBlock), s.TextColor(k.look.text2), s.Background(k.look.fill),
			s.When(func() bool { return line.Get().bad }, s.TextColor(k.look.bad), s.Background(k.look.badSoft))).
			Children(func() {
				ui.Show(func() bool { return line.Get().bad }, func() {
					ui.Icon(iconAlert).Style(s.Width(toolIconSize), s.Height(toolIconSize), s.NoShrink(true), s.AlignSelf(s.Start))
				}, func() {
					ui.Icon(iconReconnect).Style(s.Width(toolIconSize), s.Height(toolIconSize), s.NoShrink(true), s.AlignSelf(s.Start))
				})
				ui.Text(func() string { return line.Get().text }).Selectable().Style(s.FontSize(sizeCaption), s.Grow(1), s.MinWidth(0))
			})
	})
}

// bannerText is the bannerLine of a conversation, or of a new one when cv
// is nil: what the last message could not do; or a Daemon that does not
// answer. A binding that calls it follows what it reads.
func (a *App) bannerText(cv *conversation) bannerLine {
	switch {
	case cv != nil && cv.problem.Get() != "":
		return bannerLine{cv.problem.Get(), true}
	case a.problem.Get() != "":
		return bannerLine{a.problem.Get(), true}
	case a.link.Get() != linkUp && a.startFailed.Get():
		return bannerLine{text: lineStartFailed}
	case a.link.Get() != linkUp || (cv != nil && cv.down.Get()):
		return bannerLine{text: "Reconnecting. Your draft is kept."}
	}
	return bannerLine{}
}

// dropped is the queued messages of the open conversation that were dropped,
// in the order they were sent. A binding that calls it follows the
// conversation's Events.
func (c *conversations) dropped() []timeline.Queued {
	if cv := c.current(); cv != nil {
		return cv.dropped()
	}
	return nil
}

// dropped is the messages of the conversation that were dropped, less those
// the person put away and those that were refused as they were sent, since the
// sender got them back with the reason. A binding that calls it follows the
// conversation's Events.
func (cv *conversation) dropped() []timeline.Queued {
	lost := cv.state().Dropped()
	return slices.DeleteFunc(lost[min(cv.dismissed, len(lost)):], func(q timeline.Queued) bool {
		return q.Text == "" && len(q.Files) == 0 && (q.Why == string(core.RejectWhyQueueFull) || q.Why == string(core.RejectWhyTooLarge))
	})
}

// clearDropped puts the dropped messages of the open conversation away.
func (a *App) clearDropped() {
	if cv := a.convs.current(); cv != nil {
		cv.dismissed = len(cv.live.Peek().Dropped())
		cv.live.Notify()
	}
}

// droppedWhys are the words for why a queued message was dropped, by the
// reason the runtime gives, which the person never sees.
var droppedWhys = map[string]string{
	string(core.DropWhyRunEnded):      "the task ended first",
	string(core.DropWhyCommitFailed):  "saving failed",
	string(core.DropWhyDraining):      "the app was shutting down",
	string(core.DropWhyWriterFailed):  "saving failed",
	string(core.DropWhyWriterGone):    "the conversation lost its connection",
	string(core.DropWhyQueueFull):     "too many messages were waiting",
	string(core.RejectWhyTooLarge):    "the text was too long",
	string(core.DropWhyRunFailed):     "the task failed",
	string(core.DropWhySessionClosed): "the conversation was closed",
	string(core.DropWhyRewound):       "you went back to an earlier message",
	string(core.DropWhyForked):        "a copy starts with an empty queue",
}

// droppedText says how many queued messages were not sent, and why when all
// have one reason and the window knows it.
func droppedText(lost []timeline.Queued) string {
	if len(lost) == 0 {
		return ""
	}
	lead := "A queued message was not sent"
	if len(lost) > 1 {
		lead = plural(len(lost), "queued message") + " were not sent"
	}
	why := lost[0].Why
	if words, ok := droppedWhys[why]; ok && !slices.ContainsFunc(lost, func(q timeline.Queued) bool { return q.Why != why }) {
		return lead + ": " + words + "."
	}
	return lead + "."
}

// dropped builds a line for the queued messages that were dropped, with why,
// and puts their text back into the composer on demand.
func (a *App) dropped() {
	ui.Show(func() bool { return len(a.convs.dropped()) > 0 }, func() {
		a.lostLine("dropped", func() string { return droppedText(a.convs.dropped()) }, func() bool {
			return slices.ContainsFunc(a.convs.dropped(), func(q timeline.Queued) bool { return q.Text != "" })
		}, a.restoreLost, a.clearDropped)
	})
}

// lostLine builds a line that says which messages did not reach the Agent,
// with a button that restores them, while there is a text to restore, and one
// that dismisses them. key names its buttons.
func (a *App) lostLine(key string, text func() string, restorable func() bool, restore, dismiss func()) {
	ui.Row().Style(s.Gap(gapLoose), s.Padding(gapTight, gapTight, gapTight, blockPad), s.Radius(radiusBlock), s.Background(a.look.fill)).Children(func() {
		a.mark(iconDropped, a.look.text2, toolIconSize)
		ui.Text(text).Style(s.FontSize(sizeCaption), s.TextColor(a.look.text2), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
		ui.Show(restorable, func() {
			editing := func() bool { return a.draft.back.Get().edits }
			// [DATA-LOSS] a restored text would go into the message that the person edits, and with it when they cancel.
			a.textButton("restore-"+key, "Restore draft", nil, nil).Disabled(editing).Style(s.Disabled(s.Opacity(alphaMuted))).Tooltip(func() string {
				if editing() {
					return "Finish or cancel the edit first"
				}
				return ""
			}).OnClick(restore)
		})
		a.iconButton("dismiss-"+key, iconClose, "Dismiss").OnClick(dismiss)
	})
}

// restoreLost puts every message that was dropped back into the composer, in
// the order they were sent, over what the person is typing.
func (a *App) restoreLost() {
	for _, message := range a.convs.dropped() {
		if message.Text != "" {
			a.takeUp(unsent{session: a.convs.selected.Peek(), text: message.Text, files: message.Files})
		}
	}
	a.clearDropped()
}
