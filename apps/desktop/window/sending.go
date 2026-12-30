package window

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"slices"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/models"

	"github.com/jinhuang712/gotato/harness/client"
	"github.com/jinhuang712/gotato/harness/contract"
)

// send takes the composer's text as the next message. With no Daemon to take
// it the text stays, and the line over the composer says so, unless it says
// already what is wrong.
func (a *App) send(kind string) {
	if ui.Untrack(a.draft.blank) {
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
	text := withNotesText(a.draft.Peek(), a.draft.notes.Peek(), a.fromHere)
	a.draft.empty()
	a.draft.focus()
	a.submit(backend, kind, text)
	a.drafts.flush(a.draft, &a.handing)
}

// submit sends one message: the first message of a new conversation creates
// its Session, a message during a Run is queued as kind, and any other
// starts a Run, in place of an earlier message when the person picked one.
func (a *App) submit(backend Backend, kind, text string) {
	a.problem.Set("")
	cv := a.convs.currentPeek()
	if cv != nil {
		cv.problem.Set("")
	}
	handedOver := namedIn(text, a.handing.files.Peek())
	text, files := said(text), attachments(handedOver)
	sessionID := ""
	if cv != nil {
		sessionID = cv.id
	}
	prompt := contract.Prompt{Text: text, Model: ui.Untrack(a.picker.model), Effort: ui.Untrack(a.picker.effort), Attachments: files}
	a.convs.sends.begin(a.convs.selected.Peek(), &prompt)
	if len(files) > 0 {
		a.handing.recordSent(prompt.RequestID, sessionID, text, handedOver)
	}
	if back := a.draft.back.Peek(); cv != nil && back.key != "" {
		a.draft.stayHere()
		cv.place.sending = true
		a.daemon.inOrder(cv.line, func() { a.promptBack(backend, cv, prompt, back) })
		return
	}
	if cv != nil && ui.Untrack(cv.run).Running {
		cv.scrollToEnd()
		a.daemon.inOrder(cv.line, func() { a.queue(backend, cv.id, asMessage(kind, prompt)) })
		return
	}
	if cv == nil {
		a.promptNew(backend, kind, prompt)
		return
	}
	cv.place.sending = true
	prompt.After = string(ui.Untrack(cv.shown).Last)
	a.daemon.inOrder(cv.line, func() { a.prompt(backend, cv.id, kind, prompt) })
}

// unmade is a new conversation that the Daemon was asked for and has not made
// yet. The request for it is the first in its line, and the messages the person
// sends it follow, so that they are messages of one conversation, which takes
// the line over.
type unmade struct {
	line

	// workspace is the folder it was asked for with.
	workspace string
	// id is the conversation's once it is made, and err why it is not. A call
	// in the line may read them.
	id  string
	err error
	// requests tracks submissions sent before the new Session ID was assigned.
	requests []string
	// followUp holds a draft typed in "" after sending before the person started
	// another new conversation while NewSession was still in flight.
	// detached is true once letGoOpen left this creation for another new conversation,
	// and abandoned marks an in-flight creation still pending when the window closes.
	detached   bool
	abandoned  bool
	followUp   savedDraft
	followUpID string
}

// promptNew sends a message to the new conversation the person is in, which its
// first message creates.
func (a *App) promptNew(backend Backend, kind string, p contract.Prompt) {
	if a.making == nil {
		a.create(backend)
	}
	making := a.making
	making.requests = append(making.requests, p.RequestID)
	a.daemon.inOrder(&making.line, func() {
		if making.err == nil {
			a.prompt(backend, making.id, kind, p)
			return
		}
		a.daemon.post(func() {
			a.convs.sends.answered(p.RequestID)
			a.handing.discardSentByRequest(p.RequestID)
			m := unsent{
				text:     p.Text,
				files:    p.Attachments,
				why:      notSent(making.err),
				persist:  true,
				rescueID: "pending:" + p.RequestID,
				updated:  a.now(),
			}
			if making.detached {
				// [DATA-LOSS] Detached creation prompts wait in unsent and persist instead of contaminating another new conversation.
				a.unsent.Update(func(all []unsent) []unsent { return append(slices.Clone(all), m) })
				a.drafts.flush(a.draft, &a.handing)
				return
			}
			a.giveBack(m)
			a.drafts.flush(a.draft, &a.handing)
		})
	})
}

func (a *App) nextPendingID() string {
	a.nextRescue++
	return fmt.Sprintf("pending:%d-%d", os.Getpid(), a.nextRescue)
}

func (a *App) activeMakingPending() (string, int) {
	if a.making == nil || a.making.followUpID == "" {
		return "", 0
	}
	if a.making.abandoned {
		return a.making.followUpID, 0
	}
	return a.making.followUpID, os.Getpid()
}

// create asks the Daemon for the Session of the new conversation the person is
// in.
func (a *App) create(backend Backend) {
	making := &unmade{workspace: a.workspace.Peek(), followUpID: a.nextPendingID()}
	a.making = making
	a.daemon.inOrder(&making.line, func() {
		info, err := backend.NewSession(a.daemon.ctx, contract.NewSession{Workspace: making.workspace})
		making.id, making.err = info.ID, err
		a.daemon.post(func() { a.made(making, info) })
	})
}

// made takes the Daemon's answer about a new conversation, which opens unless
// the person went elsewhere.
func (a *App) made(making *unmade, info contract.SessionInfo) {
	a.pendingMaking = slices.DeleteFunc(a.pendingMaking, func(m *unmade) bool { return m == making })
	here := a.making == making
	if here {
		a.making = nil
	}
	if making.err != nil {
		a.returnMakingFollowUp(making)
		if here {
			a.drafts.flush(a.draft, &a.handing)
		}
		return
	}
	a.handing.assignSession(making.requests, info.ID)
	a.convs.add(info)
	a.convs.followNow(info.ID)
	a.convs.byID[info.ID].line = &making.line
	if !here {
		if !making.followUp.empty() && !a.drafts.putStored(info.ID, making.followUp, a.draft, &a.handing) {
			a.queueFollowUpUnsent(info.ID, making, keptFollowUpWhy)
		}
		return
	}
	if a.convs.selected.Peek() != "" {
		a.drafts.moveStored("", info.ID, a.draft, &a.handing)
		return
	}
	a.drafts.promote(info.ID, a.draft, &a.handing)
	a.choose(info.ID)
	// A folder picked meanwhile is one for the conversation the person sees.
	if picked := a.workspace.Peek(); picked != making.workspace {
		a.spaces.workIn(a.convs.currentPeek(), picked)
	}
}

func (a *App) returnMakingFollowUp(making *unmade) {
	if making.followUp.empty() {
		return
	}
	a.queueFollowUpUnsent("", making, notSent(making.err))
}

func (a *App) queueFollowUpUnsent(session string, making *unmade, why string) {
	m := unsent{
		session:  session,
		text:     said(making.followUp.text),
		files:    attachments(namedIn(making.followUp.text, making.followUp.files)),
		why:      why,
		persist:  true,
		rescueID: making.followUpID,
		updated:  making.followUp.updated,
	}
	// [DATA-LOSS] Queue detached creation failures explicitly so they never contaminate another pending conversation's composer.
	a.unsent.Update(func(all []unsent) []unsent { return append(slices.Clone(all), m) })
	a.drafts.flush(a.draft, &a.handing)
}

// prompt starts a Run of the conversation. When one goes that the window has
// not read of yet, the message is queued for it as kind. It runs off the UI
// thread.
func (a *App) prompt(backend Backend, id, kind string, p contract.Prompt) {
	err := backend.Prompt(a.daemon.ctx, id, p)
	if client.IsCode(err, string(models.CodeBusy)) {
		a.queue(backend, id, asMessage(kind, p))
		return
	}
	a.daemon.post(func() { a.sent(id, p, err) })
}

// asMessage is p as a message of a kind for the Run in flight. Should that be over,
// the message starts one of its own, as p would.
func asMessage(kind string, p contract.Prompt) contract.Message {
	return contract.Message{Kind: kind, RequestID: p.RequestID, Text: p.Text, Model: p.Model, Effort: p.Effort, Attachments: p.Attachments}
}

// queue queues a message for the Run in flight. It runs off the UI thread.
func (a *App) queue(backend Backend, id string, m contract.Message) {
	_, err := backend.Send(a.daemon.ctx, id, m)
	a.daemon.post(func() {
		a.sent(id, contract.Prompt{RequestID: m.RequestID, Text: m.Text, Attachments: m.Attachments}, err)
	})
}

// sent records how a message went: a refused one goes back to the person, and one
// that has no answer waits for the stream to show it.
func (a *App) sent(id string, p contract.Prompt, err error) {
	arrived := a.convs.sends.answered(p.RequestID)
	cv, m := a.convs.byID[id], unsent{session: id, text: p.Text, files: p.Attachments}
	if cv == nil {
		// The conversation was deleted meanwhile, and forget keeps its messages so too.
		m.session = ""
	}
	switch {
	case err == nil || arrived:
		a.handing.dropSent()
	case client.NotRun(err):
		m.why = a.refused(cv, p.RequestID, err)
		m.persist = true
		m.rescueID = "pending:" + p.RequestID
		m.updated = a.now()
		a.giveBack(m)
		a.drafts.flush(a.draft, &a.handing)
	default:
		m.request = p.RequestID
		a.keepUnsure(m)
	}
}

// failedToSend says that a message was not sent.
const failedToSend = "The message was not sent"

// notSent says that a message was not sent, and why.
func notSent(err error) string { return problemOf(failedToSend, err) }

// refused takes note that the Daemon refused a message, and returns why, or
// "" when the line over the composer already says what to do. cv is nil when
// the conversation is deleted.
func (a *App) refused(cv *conversation, requestID string, err error) string {
	if cv != nil {
		cv.place.sending = false
	}
	a.handing.discardSentByRequest(requestID)
	if a.models.unconnected() && client.IsCode(err, contract.CodeNoKey) {
		return ""
	}
	return notSent(err)
}

// abort stops the Run in flight of the open conversation. One stop of a Run
// is one request: a further press while that Run is stopping asks the Daemon
// for nothing, unless the Daemon refused the first.
func (a *App) abort() {
	cv := a.convs.currentPeek()
	if cv == nil {
		return
	}
	run := ui.Untrack(cv.run)
	if run.Running && run.ID != "" && cv.stopAsked.Peek() == run.ID {
		return
	}
	runID := run.ID
	cv.stopAsked.Set(runID)
	tell(a.daemon, func(daemon Backend, ctx context.Context) error {
		return daemon.Abort(ctx, cv.id)
	}, func(err error) {
		if err != nil {
			cv.problem.Set(problemOf("The task could not be stopped", err))
			// The stop did not reach the Run, so the next press asks again.
			if cv.stopAsked.Peek() == runID {
				cv.stopAsked.Set("")
			}
		}
	})
}

// fromHere writes a path as the next message names it: from the folder of the
// conversation on, or whole outside it.
func (a *App) fromHere(path string) string {
	return cmp.Or(reviewPath(ui.Untrack(a.here), path), path)
}
