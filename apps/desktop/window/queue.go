package window

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/models"
)

// queued is the messages that wait for the Run of the open conversation. A
// binding that calls it follows the conversation's Events.
func (a *App) queued() []timeline.Queued {
	if cv := a.conv(); cv != nil {
		return cv.state().Queue()
	}
	return nil
}

// queueBlock builds the messages that wait for the Run: one line each, cut to
// one line of text, in a block of their own on the composer.
func (a *App) queueBlock() {
	ui.Show(func() bool { return len(a.queued()) > 0 }, func() {
		a.block().Style(s.Padding(0, blockPad, blockFoot-4, blockPad)).Children(func() {
			ui.Row().Style(s.Height(blockHead - 4)).Children(func() {
				ui.Text("Queued").Style(s.FontSize(sizeUI), s.TextColor(a.look.text2))
			})
			ui.For(a.queued, func(m timeline.Queued) string { return string(m.ID) }, a.queueLine)
		})
	})
}

// queueLine builds one queued message: its text, and when it is taken if
// that is not the next step. With the pointer on the line or the keyboard in
// it, Edit and Remove take the place of that note. A message that interrupts
// has taken effect, so it has neither.
func (a *App) queueLine(m timeline.Queued) {
	text := contract.PlainMarks(m.Text, m.Files)
	if text == "" {
		text = "A message sent from another window"
	}
	waits := string(m.Source) != contract.MessageInterrupt
	ui.Row().Group().Style(s.Height(queueRow), s.Gap(gapLoose+2)).Children(func() {
		ui.Text(text).Style(s.FontSize(sizeUI), s.TextColor(a.look.text), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
		ui.Row().Style(s.Height(queueRow), s.NoShrink(true), s.Justify(s.End), s.MinWidth(2*barHeight)).Children(func() {
			if note := queueNote(string(m.Source)); note != "" {
				label := ui.Text(note).Style(s.FontSize(sizeCaption), s.TextColor(a.look.muted), s.SingleLine(true))
				if waits {
					label.Style(s.GroupHover(s.Opacity(0)), s.GroupFocusWithin(s.Opacity(0)))
				}
			}
			if waits {
				a.queueButtons(m)
			}
		})
	})
}

// queueButtons builds Edit and Remove of a queued message. They end where the
// text of the block does.
func (a *App) queueButtons(m timeline.Queued) {
	const inset = (barHeight - stepIcon) / 2
	ui.Row().Style(s.Position(s.Absolute), s.Right(-inset), s.Top((queueRow-barHeight)/2), s.Opacity(0), s.GroupHover(s.Opacity(1)), s.GroupFocusWithin(s.Opacity(1))).Children(func() {
		a.queueButton("edit-"+string(m.ID), iconEdit, "Edit").OnClick(func() {
			a.withdraw(m.ID, func(text string) { a.takeUp(contract.SplitAttachments(text)) })
		})
		a.queueButton("remove-"+string(m.ID), iconClose, "Remove").OnClick(func() { a.withdraw(m.ID, func(string) {}) })
	})
}

// queueButton builds one of the buttons of a queued message.
func (a *App) queueButton(key string, svg *ui.SVG, label string) ui.Element {
	return a.iconButtonOf(key, svg, label, barHeight, stepIcon).Style(s.Width(barHeight), s.Radius(radiusControl-2), s.TextColor(a.look.muted), s.Hover(s.TextColor(a.look.text2)))
}

// withdraw takes a queued message of the open conversation back, and hands
// its text to then.
func (a *App) withdraw(id models.MessageID, then func(text string)) {
	cv := a.conv()
	if cv == nil || a.cfg.Backend == nil {
		return
	}
	go func() {
		back, err := a.cfg.Backend.Withdraw(a.ctx, cv.id, string(id))
		a.cfg.Post(func() {
			switch {
			case err == nil:
				then(back.Text)
			case client.IsCode(err, string(models.CodeInvalidState)):
				// The Agent took the message first, and the conversation shows it.
			default:
				cv.problem.Set(err.Error())
			}
		})
	}()
}

// takeUp puts a message that was not sent in the composer, over what the
// person is typing.
func (a *App) takeUp(text string, files []contract.Attachment) {
	text = a.adopt(text, files)
	if typed := a.draft.Peek(); strings.TrimSpace(typed) != "" {
		text += "\n\n" + typed
	}
	a.write(text)
	a.focusComposer()
}
