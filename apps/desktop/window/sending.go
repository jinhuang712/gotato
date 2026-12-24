package window

import (
	"cmp"
	"context"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/models"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
)

// send takes the composer's text as the next message. With no Daemon to take
// it the text stays, and the line over the composer says so, unless it says
// already what is wrong.
func (a *App) send(kind string) {
	text := a.draft.Peek()
	if strings.TrimSpace(text) == "" {
		a.draft.empty()
		a.draft.focus()
		return
	}
	backend, ok := a.daemon.reach()
	if !ok {
		// [DATA-LOSS] nobody would give the message back.
		if a.problem.Peek() == "" {
			a.problem.Set(notSent(errNoDaemon))
		}
		return
	}
	a.draft.empty()
	a.draft.focus()
	a.submit(backend, kind, text)
}

// submit sends one message: the first message of a new conversation creates
// its Session, a message during a Run is queued as kind, and any other
// starts a Run, in place of an earlier message when the person picked one.
func (a *App) submit(backend Backend, kind, text string) {
	a.problem.Set("")
	cv := a.convs.current()
	if cv != nil {
		cv.problem.Set("")
	}
	text, handedOver := a.handing.addressed(text)
	files := attachments(handedOver)
	if len(files) > 0 {
		a.handing.sent[strings.TrimSpace(text)] = handedOver
	}
	prompt := contract.Prompt{Text: text, Model: a.picker.model(), Effort: a.picker.effort(), Attachments: files}
	if back := a.draft.back.Peek(); cv != nil && back.key != "" {
		a.draft.stayHere()
		cv.place.sending = true
		cv.inOrder(func() { a.promptBack(backend, cv, prompt, back) })
		return
	}
	if cv != nil && ui.Untrack(cv.run).Running {
		cv.scrollToEnd()
		cv.inOrder(func() { a.queue(backend, cv.id, contract.Message{Kind: kind, Text: text, Attachments: files}) })
		return
	}
	if cv == nil {
		a.promptNew(backend, kind, prompt)
		return
	}
	cv.place.sending = true
	prompt.After = string(ui.Untrack(cv.shown).Last)
	cv.inOrder(func() { a.prompt(backend, cv.id, kind, prompt) })
}

// unmade is a new conversation that the Daemon was asked for and has not made
// yet. The request for it is the first in its line, and the messages the person
// sends it follow, so that they are messages of one conversation, which takes
// the line over.
type unmade struct {
	line

	// id is the conversation's once it is made, and err why it is not. A call
	// in the line may read them.
	id  string
	err error
}

// promptNew sends a message to the new conversation the person is in, which its
// first message creates.
func (a *App) promptNew(backend Backend, kind string, p contract.Prompt) {
	if a.making == nil {
		a.create(backend)
	}
	making := a.making
	making.inOrder(func() {
		if making.err == nil {
			a.prompt(backend, making.id, kind, p)
			return
		}
		a.daemon.post(func() {
			delete(a.handing.sent, strings.TrimSpace(p.Text))
			a.giveBack(unsent{text: p.Text, files: p.Attachments, why: notSent(making.err)})
		})
	})
}

// create asks the Daemon for the Session of the new conversation the person is
// in, which opens once it is made unless they went elsewhere.
func (a *App) create(backend Backend) {
	making, workspace := &unmade{}, a.workspace.Peek()
	a.making = making
	making.inOrder(func() {
		info, err := backend.NewSession(a.daemon.ctx, contract.NewSession{Workspace: workspace})
		making.id, making.err = info.ID, err
		a.daemon.post(func() {
			here := a.making == making
			if here {
				a.making = nil
			}
			if err != nil {
				return
			}
			a.convs.add(info)
			a.convs.followNow(info.ID)
			a.convs.byID[info.ID].line = &making.line
			if here && a.convs.selected.Peek() == "" {
				a.choose(info.ID)
			}
		})
	})
}

// prompt starts a Run of the conversation. When one goes that the window has
// not read of yet, the message is queued for it as kind. It runs off the UI
// thread.
func (a *App) prompt(backend Backend, id, kind string, p contract.Prompt) {
	err := backend.Prompt(a.daemon.ctx, id, p)
	if client.IsCode(err, string(models.CodeBusy)) {
		a.queue(backend, id, contract.Message{Kind: kind, Text: p.Text, Attachments: p.Attachments})
		return
	}
	a.daemon.post(func() { a.sent(id, p.Text, p.Attachments, err) })
}

// line is what the person sends one conversation, which the Daemon takes in the
// order they sent it. The zero line is empty.
type line struct {
	// lastSent is closed once the Daemon answered the last call of the line. It
	// is nil before the first.
	lastSent chan struct{}
}

// inOrder runs send, which sends a message of the conversation, off the UI
// thread and after the Daemon answered the ones before it.
func (l *line) inOrder(send func()) {
	turn := l.takeTurn()
	go func() {
		defer turn()()
		send()
	}()
}

// takeTurn puts a call about the conversation in line behind those the person
// made before it. The call waits for its turn off the UI thread, and what turn
// gives lets the next one go.
func (l *line) takeTurn() (turn func() (done func())) {
	before, last := l.lastSent, make(chan struct{})
	l.lastSent = last
	return func() func() {
		if before != nil {
			<-before
		}
		return func() { close(last) }
	}
}

// queue queues a message for the Run in flight. It runs off the UI thread.
func (a *App) queue(backend Backend, id string, m contract.Message) {
	sent, err := backend.Send(a.daemon.ctx, id, m)
	a.daemon.post(func() {
		if cv := a.convs.byID[id]; cv != nil && err == nil && sent.Queued {
			cv.live.Peek().NoteQueued(models.MessageID(sent.MessageID), cmp.Or(sent.Text, m.Text))
			cv.live.Notify()
		}
		a.sent(id, m.Text, m.Attachments, err)
	})
}

// sent records how a message went: a refused one goes back to the person.
func (a *App) sent(id, text string, files []contract.Attachment, err error) {
	cv := a.convs.byID[id]
	switch {
	case cv == nil:
	case err == nil:
		a.handing.dropSent()
	default:
		a.giveBack(unsent{session: id, text: text, files: files, why: a.refused(cv, text, err)})
	}
}

// refusedWhys are the words for a message over a limit, by the end of the
// runtime's message.
// [WORKAROUND] the error has one code for both limits; it goes once the error names the limit.
var refusedWhys = map[string]string{
	"buffer is full":                    "too many messages are waiting",
	"is over the maximum Message bytes": "the text is too long",
}

// failedToSend says that a message was not sent.
const failedToSend = "The message was not sent"

// notSent says that a message was not sent, and why.
func notSent(err error) string {
	for end, words := range refusedWhys {
		if strings.HasSuffix(err.Error(), end) {
			return sentence(failedToSend + ": " + words)
		}
	}
	return problemOf(failedToSend, err)
}

// refused takes note that the Daemon refused a message, and returns why, or
// "" when the line over the composer already says what to do.
func (a *App) refused(cv *conversation, text string, err error) string {
	delete(a.handing.sent, strings.TrimSpace(text))
	cv.place.sending = false
	if a.models.unconnected() && client.IsCode(err, contract.CodeNoKey) {
		return ""
	}
	return notSent(err)
}

// abort stops the Run in flight of the open conversation. One stop of a Run
// is one request: a further press while that Run is stopping asks the Daemon
// for nothing, unless the Daemon refused the first.
func (a *App) abort() {
	cv := a.convs.current()
	if cv == nil {
		return
	}
	run := ui.Untrack(cv.run)
	if run.Running && run.ID != "" && cv.stopAsked == run.ID {
		return
	}
	cv.stopAsked = run.ID
	tell(a.daemon, func(daemon Backend, ctx context.Context) error {
		return daemon.Abort(ctx, cv.id)
	}, func(err error) {
		if err != nil {
			cv.problem.Set(problemOf("The task could not be stopped", err))
			// The stop did not reach the Run, so the next press asks again.
			cv.stopAsked = ""
		}
	})
}
