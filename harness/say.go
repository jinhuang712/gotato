package harness

import (
	"context"
	"errors"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/runtime/host"
)

// saying is a message to a Session, from a person or from another Session.
type saying struct {
	by   asker
	kind host.MessageKind
	// prompt is the message, as a Run of its own is started with it.
	prompt contract.Prompt
	// kept are the files of the message that were prepared for a queue. prompt
	// has them no more.
	kept handedOver
}

// mayStart reports whether the message starts a Run when none is in flight. An
// interrupt of a person is for the Run they see, and starts none.
func (m *saying) mayStart() bool {
	return m.by != askedByPerson || m.kind != host.MessageKindInterrupt
}

// own is the prompt of a Run that the message starts.
func (m *saying) own() contract.Prompt {
	own := m.prompt
	own.Text = m.kept.join(own.Text)
	return own
}

// delivery is what became of a message: a Run in flight has it in its queue as
// messageID, in the words of text, or it started a Run.
type delivery struct {
	messageID, text string
	started         *launchHandle
}

// say puts a message into the queue of the Session's Run in flight, or starts a
// Run with it when there is none. It waits for a Run that is only reserved
// until that is launched or given back, and fails when that was stopped.
func (h *Harness) say(ctx context.Context, id string, m saying) (delivery, error) {
	for {
		mayWait, err := h.awaitQueue(ctx, id, &m)
		if err != nil {
			return delivery{}, notRun(err)
		}
		if mayWait {
			queued, err := h.queue(ctx, id, &m)
			if !m.mayStart() || !errors.Is(err, host.ErrNoRun) {
				return queued, err
			}
		}
		started, err := h.startRun(ctx, id, m.by, m.own(), nil)
		// [CONCURRENCY] a Run began since, and takes the message.
		if !errors.Is(err, errRunInFlight) {
			return delivery{started: started}, err
		}
	}
}

// awaitQueue waits while a Run of the Session is only reserved, and reports
// whether the queue of a Run is to be asked before the message starts one.
func (h *Harness) awaitQueue(ctx context.Context, id string, m *saying) (bool, error) {
	launched, err := h.sessions.awaitLaunch(ctx, id)
	if err != nil {
		return false, err
	}
	// A person's message was brought to where the Session runs, and what a Run
	// needs is checked before its files are kept. For an Agent's, the Runner
	// looks whether another Instance has the Session.
	return launched || m.by != askedByPerson || !m.mayStart(), nil
}

// queue puts a message into the queue of the Run in flight, and starts none.
func (h *Harness) queue(ctx context.Context, id string, m *saying) (delivery, error) {
	text, err := h.queuedText(ctx, id, m)
	if err != nil {
		return delivery{}, notRun(err)
	}
	sent, err := h.runner.Send(ctx, host.MessageRequest{SessionID: id, Kind: m.kind, Text: text, QueueOnly: true})
	if errors.Is(err, host.ErrNoRun) {
		err = notRun(err)
	}
	return delivery{messageID: sent.MessageID, text: text}, err
}

// queuedText is the text of a message as a Run in flight takes it, with its
// files, which are kept once however often it is asked for.
func (h *Harness) queuedText(ctx context.Context, id string, m *saying) (string, error) {
	body, err := h.queuedBody(ctx, id, m.prompt.Text)
	if err != nil {
		return "", err
	}
	if len(m.prompt.Attachments) > 0 {
		f, err := h.facts(ctx, id)
		if err != nil {
			return "", err
		}
		if m.kept, err = h.prepareAttachments(ctx, id, f.filesOf(id), m.prompt.Attachments); err != nil {
			return "", err
		}
		m.prompt.Attachments = nil
	}
	return m.kept.join(body), nil
}

// sayFromAgent is say for a report or a message of another Session. It notes
// that no person started the Run, or whose the message in the queue is.
func (h *Harness) sayFromAgent(ctx context.Context, id string, kind host.MessageKind, text string) (delivery, error) {
	sent, err := h.say(ctx, id, saying{by: askedByAgent, kind: kind, prompt: contract.Prompt{Text: text}})
	if sent.started != nil {
		h.sessions.noteWoken(id)
	}
	if sent.messageID != "" {
		// [LIVENESS] the sender waits for no write to the Session of another.
		h.work.Go(func() { h.keep(id, map[string]string{contract.SessionAgentMessage: sent.messageID}) })
	}
	return sent, err
}
