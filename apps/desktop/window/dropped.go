package window

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// dropped is the queued messages of the open conversation that were dropped, in
// the order they were sent, less those the person put away. A binding that calls
// it follows the conversation's Events.
func (c *conversations) dropped() []timeline.Queued {
	if cv := c.current(); cv != nil {
		return cv.state().Dropped()
	}
	return nil
}

// clearDropped puts the dropped messages of the open conversation away.
func (a *App) clearDropped() {
	if cv := a.convs.currentPeek(); cv != nil {
		for _, q := range cv.live.Peek().Dropped() {
			a.handing.discardSentText(cv.id, q.Text)
		}
		cv.live.Peek().PutAwayDropped()
		cv.live.Notify()
	}
}

// droppedWhys are the words for why a queued message was dropped, by the
// reason the runtime gives, which the person never sees.
var droppedWhys = map[core.DropWhy]string{
	core.DropWhyRunEnded:      "the task ended first",
	core.DropWhyCommitFailed:  "saving failed",
	core.DropWhyDraining:      "the app was shutting down",
	core.DropWhyWriterFailed:  "saving failed",
	core.DropWhyWriterGone:    "the conversation lost its connection",
	core.DropWhyQueueFull:     "too many messages were waiting",
	core.DropWhyRunFailed:     "the task failed",
	core.DropWhySessionClosed: "the conversation was closed",
	core.DropWhyRewound:       "you went back to an earlier message",
	core.DropWhyForked:        "a copy starts with an empty queue",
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

// droppedLine builds a line for the queued messages that were dropped, with why,
// and puts their text back into the composer on demand.
func (a *App) droppedLine() {
	ui.Show(func() bool { return len(a.convs.dropped()) > 0 }, func() {
		a.lostLine("dropped", func() string { return droppedText(a.convs.dropped()) }, a.restoreLost, a.clearDropped)
	})
}

// lostLine builds a line that says which messages did not reach the Agent,
// with a button that restores them and one that dismisses them. key names its
// buttons.
func (a *App) lostLine(key string, text func() string, restore, dismiss func()) {
	ui.Row().Style(s.Gap(gapLoose), s.Padding(gapTight, gapTight, gapTight, blockPad), s.Radius(radiusBlock), s.Background(colors.fill)).Children(func() {
		iconIn(iconDropped, colors.text2, toolIconSize)
		ui.Text(text).Style(s.FontSize(sizeCaption), s.TextColor(colors.text2), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
		editing := func() bool { return a.draft.back.Get().edits }
		// [DATA-LOSS] a restored text would go into the message that the person edits, and with it when they cancel.
		textButton("restore-"+key, "Restore draft", nil, nil).Disabled(editing).Style(s.Disabled(s.Opacity(alphaMuted))).Tooltip(func() string {
			if editing() {
				return "Finish or cancel the edit first"
			}
			return ""
		}).OnClick(restore)
		iconButton("dismiss-"+key, iconClose, "Dismiss").OnClick(dismiss)
	})
}

// restoreLost puts every message that was dropped back into the composer, in
// the order they were sent, over what the person is typing.
func (a *App) restoreLost() {
	for _, message := range ui.Untrack(a.convs.dropped) {
		a.takeUp(unsent{session: a.convs.selected.Peek(), text: message.Text, files: message.Files})
	}
	a.clearDropped()
}
