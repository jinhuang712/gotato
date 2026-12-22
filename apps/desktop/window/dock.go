package window

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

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
	// noticeIconTop lowers a 14pt icon to align with the first line of text
	// in a multi-line tip, banner, or failure block, and noticePillIcon is the
	// size of the icon inside centered pills and compaction dividers.
	noticeIconTop  = 2
	noticePillIcon = 12
)

// dockBlocks builds what sits over the composer: a banner when something is
// wrong, the way to connect a model while none is, a suggested size, the
// rules the Agent suggests, the cards that stand there, and the messages that wait. Each shows while it has
// something to show, in the open conversation.
func (a *App) dockBlocks() {
	a.banner()
	a.connectLine()
	a.dropped()
	a.sizeHint()
	a.ruleCard()
	a.cardsIn(placeComposer)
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
	a.lineBlock(ui.NewMemo(func() bannerLine { return a.bannerText(a.conv()) }))
}

// lineBlock builds a bannerLine as a block with its icon, while it has a text.
func (a *App) lineBlock(line *ui.Memo[bannerLine]) {
	ui.Show(func() bool { return line.Get().text != "" }, func() {
		ui.Row().Style(s.Gap(gapLoose), s.Align(s.Start), s.Padding(gapLoose, blockPad), s.Radius(radiusControl), s.TextColor(a.look.text2), s.Background(a.look.fill),
			s.When(func() bool { return line.Get().bad }, s.TextColor(a.look.bad), s.Background(a.look.badSoft))).
			Children(func() {
				ui.Show(func() bool { return line.Get().bad }, func() {
					ui.Icon(iconAlert).Style(s.Width(toolIconSize), s.Height(toolIconSize), s.NoShrink(true), s.AlignSelf(s.Start), s.Margin(noticeIconTop, 0, 0, 0))
				}, func() {
					ui.Icon(iconReconnect).Style(s.Width(toolIconSize), s.Height(toolIconSize), s.NoShrink(true), s.AlignSelf(s.Start), s.Margin(noticeIconTop, 0, 0, 0))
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

// lastDropped is the last queued message of the open conversation that was
// dropped, if any. A binding that calls it follows the conversation's
// Events.
func (a *App) lastDropped() (timeline.Queued, bool) {
	cv := a.conv()
	if cv == nil {
		return timeline.Queued{}, false
	}
	lost := cv.dropped()
	if len(lost) == 0 {
		return timeline.Queued{}, false
	}
	return lost[len(lost)-1], true
}

// dropped is the messages of the conversation that were dropped, less those
// the person put away. A binding that calls it follows the conversation's
// Events.
func (cv *conversation) dropped() []timeline.Queued {
	lost := cv.state().Dropped()
	return lost[min(cv.dismissed, len(lost)):]
}

// clearDropped puts the dropped messages of the open conversation away.
func (a *App) clearDropped() {
	if cv := a.conv(); cv != nil {
		cv.dismissed = len(cv.live.Peek().Dropped())
		cv.live.Notify()
	}
}

// droppedWhys are the words for why a queued message was dropped, by the
// reason the runtime gives, which the person never sees.
var droppedWhys = map[string]string{
	"run_ended":      "the task ended first",
	"commit_failed":  "it could not be saved",
	"draining":       "the app was shutting down",
	"writer_failed":  "it could not be saved",
	"writer_gone":    "the conversation lost its connection",
	"queue_full":     "too many messages were waiting",
	"too_large":      "it was too long",
	"run_failed":     "the task failed",
	"session_closed": "the conversation was closed",
	"rewound":        "you went back before it",
	"forked":         "the copy starts without it",
	"withdrawn":      "you took it back",
}

// droppedText says that a queued message was not sent, and why when the reason
// is one the window knows.
func droppedText(why string) string {
	const lead = "A queued message was not sent"
	if words, ok := droppedWhys[why]; ok {
		return lead + ": " + words + "."
	}
	return lead + "."
}

// dropped builds a line for the last queued message that was dropped, with
// why, and puts its text back into the composer on demand.
func (a *App) dropped() {
	shown := func() bool { _, ok := a.lastDropped(); return ok }
	ui.Show(shown, func() {
		ui.Row().Style(s.Gap(gapLoose), s.Padding(gapTight, gapTight, gapTight, blockPad), s.Radius(radiusBlock), s.Background(a.look.fill)).Children(func() {
			why := func() string {
				last, _ := a.lastDropped()
				return droppedText(last.Why)
			}
			a.mark(iconDropped, a.look.text2, toolIconSize)
			ui.Text(why).Style(s.FontSize(sizeCaption), s.TextColor(a.look.text2), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
			ui.Show(func() bool { last, _ := a.lastDropped(); return last.Text != "" }, func() {
				a.textButton("restore", "Restore draft", nil, nil).OnClick(func() {
					cv := a.conv()
					if cv == nil {
						return
					}
					if lost := cv.dropped(); len(lost) > 0 {
						last := lost[len(lost)-1]
						a.takeUp(last.Text, last.Files)
					}
					a.clearDropped()
				})
			})
			a.iconButton("dismiss-dropped", iconClose, "Dismiss").OnClick(a.clearDropped)
		})
	})
}
