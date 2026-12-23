package window

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/timeline"
)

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

// droppedLine builds a line for the queued messages that were dropped, with why,
// and puts their text back into the composer on demand.
func (a *App) droppedLine() {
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
