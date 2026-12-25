package harness

import (
	"context"
	"errors"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/runtime/host"
)

// saying is a message to a Session, from a person or from another Session.
type saying struct {
	spoken

	kind host.MessageKind
}

// mayStart reports whether the message starts a Run when none is in flight. An
// interrupt of a person is for the Run they see, and starts none.
func (m *saying) mayStart() bool {
	return m.from != nil || m.kind != host.MessageKindInterrupt
}

// delivery is what became of a message: a Run in flight has it in its queue as
// messageID, or it started a Run.
type delivery struct {
	messageID string
	started   *launchHandle
}

// say puts a message into the queue of the Session's Run in flight, or starts a
// Run with it when there is none. It waits for a Run that is only reserved
// until that is launched or given back, and fails when that was stopped.
func (h *Harness) say(ctx context.Context, id string, m saying) (sent delivery, err error) {
	defer func() { h.freeLabels(id, &m.spoken, err) }()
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
		started, err := h.startSpoken(ctx, id, &m.spoken, nil)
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
	return launched || m.from != nil || !m.mayStart(), nil
}

// queue puts a message into the queue of the Run in flight, and starts none.
func (h *Harness) queue(ctx context.Context, id string, m *saying) (delivery, error) {
	instructions, err := h.queuedInstructions(ctx, id, &m.spoken)
	if err == nil {
		err = h.prepare(ctx, id, &m.spoken)
	}
	if err != nil {
		return delivery{}, notRun(err)
	}
	text, kept := m.said().Written(m.lead, instructions)
	sent, err := h.runner.Send(ctx, host.MessageRequest{SessionID: id, Kind: m.kind, Text: text, Metadata: kept, RequestID: m.RequestID, QueueOnly: true})
	if errors.Is(err, host.ErrNoRun) {
		err = notRun(err)
	}
	return delivery{messageID: sent.MessageID}, err
}

// sayFromAgent is say for words that no person wrote. It names the request after
// their sender, and notes that no person started the Run.
func (h *Harness) sayFromAgent(ctx context.Context, id string, from contract.Sender, kind host.MessageKind, words string) (delivery, error) {
	sent, err := h.say(ctx, id, saying{kind: kind, from: &from, RequestID: contract.AgentRequestID(from.ID), Text: words})
	if sent.started != nil {
		h.sessions.noteWoken(id)
	}
	return sent, err
}
