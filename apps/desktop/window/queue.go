package window

import (
	"context"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/models"
)

// The sizes of the block of the messages that wait, in points.
const (
	// queueTrim is how much less its first line and the room under its last
	// one take than those of the other blocks of the dock.
	queueTrim = 4
	// queueApart is the room between the text of a message and its end.
	queueApart = gapLoose + 2
	// queueMaxRows caps visible queued messages before the queue scrolls.
	queueMaxRows = 5
)

// queued is the messages that wait for the Run of the open conversation. A
// binding that calls it follows the conversation's Events.
func (c *conversations) queued() []timeline.Queued {
	if cv := c.current(); cv != nil {
		return cv.state().Queue()
	}
	return nil
}

// queueBlock builds the messages that wait for the Run: one line each, cut to
// one line of text, in a block of their own directly over the composer. Their
// text starts where that of the message being typed does.
func (a *App) queueBlock() {
	ui.Show(func() bool { return len(a.convs.queued()) > 0 }, func() {
		block().Style(
			s.Padding(0, composerPadSide, blockFoot-queueTrim, composerPadSide),
			s.Overflow(s.Clip),
			s.Dynamic(func() s.Attr { return s.MaxHeight(a.dockQueueCap()) }),
		).Children(func() {
			ui.Row().Style(s.Height(blockHead-queueTrim), s.Gap(gapTight)).Children(func() {
				iconIn(iconQueue, colors.text2, toolIconSize)
				ui.Text("Queued").Style(s.FontSize(sizeUI), s.TextColor(colors.text2))
			})
			ui.ScrollView().Style(s.Dynamic(func() s.Attr { return s.MaxHeight(a.dockQueueListCap()) })).Children(func() {
				ui.Column().Children(func() {
					ui.For(a.convs.queued, func(m timeline.Queued) string { return string(m.ID) }, a.queueLine)
				})
			})
		})
	})
}

// takesBack reports whether a queued message can still be taken back. One that
// interrupts has taken effect.
func takesBack(m timeline.Queued) bool { return string(m.Source) != contract.MessageInterrupt }

// queueLine builds one queued message: its text and its queueEnd, and while it
// waits its menu.
func (a *App) queueLine(m timeline.Queued) {
	line := ui.Row().Group().Style(s.Height(queueRow), s.Gap(queueApart))
	line.Children(func() {
		ui.Text(contract.PlainMarks(m.Text, m.Files)).Style(s.FontSize(sizeUI), s.TextColor(colors.text), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
		a.queueEnd(m)
	})
	if takesBack(m) {
		a.queueMenu(line, m.ID)
	}
}

// queueMenu gives the line of a message that waits its menu: Edit and Remove.
func (a *App) queueMenu(line ui.Element, id models.MessageID) {
	a.popups.contextMenu(line, func(m *letterMenu) {
		m.Item("Edit", ui.KeyE).Icon(iconEdit).OnClick(func() { a.editQueued(id) })
		m.Item("Remove", ui.KeyR).Danger(iconClose).OnClick(func() { a.removeQueued(id) })
	})
}

// queueEnd builds the end of a queued message's line: when the message is
// taken, if that is not the next step. With the pointer on the line or the
// keyboard in it, Edit and Remove of one that waits take the place of that note.
func (a *App) queueEnd(m timeline.Queued) {
	ui.Row().Style(s.Height(queueRow), s.NoShrink(true), s.Justify(s.End), s.MinWidth(2*barHeight)).Children(func() {
		if note := queueNote(string(m.Source)); note != "" {
			label := ui.Text(note).Style(s.FontSize(sizeCaption), s.TextColor(colors.muted), s.SingleLine(true))
			if takesBack(m) {
				label.Style(s.GroupHover(s.Opacity(0)), s.GroupFocusWithin(s.Opacity(0)))
			}
		}
		if takesBack(m) {
			a.queueButtons(m)
		}
	})
}

// queueButtons builds Edit and Remove of a queued message. They end where the
// text of the block does.
func (a *App) queueButtons(m timeline.Queued) {
	ui.Row().Style(s.Position(s.Absolute), s.Right(-stepInset), s.Top((queueRow-barHeight)/2), onItsRow).Children(func() {
		rowButton("edit-"+string(m.ID), iconEdit, "Edit").OnClick(func() { a.editQueued(m.ID) })
		rowButton("remove-"+string(m.ID), iconClose, "Remove").OnClick(func() { a.removeQueued(m.ID) })
	})
}

// editQueued takes a queued message back into the composer.
func (a *App) editQueued(id models.MessageID) {
	asked := a.stands()
	a.withdraw(id, func(session string, back contract.Withdrawn) {
		m := unsent{session: session, why: "You took this message out of the queue.", text: back.Text, files: back.Attachments}
		if a.takeUp(m) && a.stands() == asked {
			a.draft.focus()
		}
	})
}

// removeQueued takes a queued message back for good.
func (a *App) removeQueued(id models.MessageID) {
	a.withdraw(id, func(string, contract.Withdrawn) {})
}

// withdraw takes a queued message of the open conversation back, and hands
// the conversation and the message to then.
func (a *App) withdraw(id models.MessageID, then func(session string, back contract.Withdrawn)) {
	cv := a.convs.currentPeek()
	if cv == nil {
		return
	}
	ask(a.daemon, func(daemon Backend, ctx context.Context) (contract.Withdrawn, error) {
		return daemon.Withdraw(ctx, cv.id, string(id))
	}, func(back contract.Withdrawn, err error) {
		switch {
		case err == nil:
			a.handing.discardSentByMessage(id)
			then(cv.id, back)
		case client.IsCode(err, string(models.CodeInvalidState)):
			// The Agent took the message first, and the conversation shows it.
		default:
			cv.problem.Set(problemOf("The message could not be taken back", err))
		}
	})
}
