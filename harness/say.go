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
	// text is what a Run in flight takes into its queue.
	text string
	// prompt is what a Run of its own is started with. Its Text is empty when the
	// message is only for a Run in flight.
	prompt contract.Prompt
}

// say puts a message into the queue of the Session's Run in flight, and answers
// with its ID there. With no Run in flight it starts one and answers with that.
func (h *Harness) say(ctx context.Context, id string, m saying) (queuedID string, started *launchHandle, err error) {
	queuedID, err = h.queue(ctx, id, m)
	if m.prompt.Text == "" || !errors.Is(err, host.ErrNoRun) {
		return queuedID, nil, err
	}
	started, err = h.startRun(ctx, id, m.by, m.prompt, nil)
	if !errors.Is(err, host.ErrBusy) {
		return "", started, err
	}
	// [CONCURRENCY] a Run began since, and takes the message.
	if queuedID, queueErr := h.queue(ctx, id, m); queueErr == nil {
		return queuedID, nil, nil
	}
	return "", nil, err
}

// queue puts a message into the queue of the Run in flight, and starts none.
func (h *Harness) queue(ctx context.Context, id string, m saying) (messageID string, err error) {
	sent, err := h.runner.Send(ctx, host.MessageRequest{SessionID: id, Kind: m.kind, Text: m.text, QueueOnly: true})
	return sent.MessageID, err
}

// sayFromAgent is say for a report or a message of another Session. It notes
// that no person started the Run.
func (h *Harness) sayFromAgent(ctx context.Context, id string, kind host.MessageKind, text string) (queuedID string, started *launchHandle, err error) {
	queuedID, started, err = h.say(ctx, id, saying{by: askedByAgent, kind: kind, text: text, prompt: contract.Prompt{Text: text}})
	if started != nil {
		h.sessions.noteWoken(id)
	}
	return queuedID, started, err
}
