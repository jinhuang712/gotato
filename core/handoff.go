package core

import (
	"context"

	"github.com/jinhuang712/gotato/models"
)

// keepsQueued says whether a Run that ends with status leaves its queues for
// the host.
func (s *Session) keepsQueued(status RunStatus) bool {
	return s.host.handoff && (status == RunStatusCompleted || status == RunStatusFailed)
}

// Queued is a message that waited in a queue when a Run ended.
type Queued struct {
	Message models.Message
	Source  MessageSource
	number  uint64
}

// queuedNotice returns the queue entry of a notice that was reported queued
// already, as number, the notice_queued Event that said so. A host that keeps a
// notice between Runs gives it to the next Session with requeue.
func queuedNotice(message models.Message, number uint64) Queued {
	return Queued{Message: message, Source: MessageSourceNotice, number: number}
}

// control is the message as the next Run takes it. An Interrupt becomes a
// Steer, since no model call is in flight to cut short.
func (q Queued) control() control {
	source := q.Source
	if source == MessageSourceInterrupt {
		source = MessageSourceSteer
	}
	c := newControl(q.Message, source)
	c.number = q.number
	return c
}

// takeQueued removes and returns every message that waits, notices too, in the
// order they were accepted. It is for a host that set withQueueHandoff, between
// Runs: it takes them without a drop Event, and the host starts the next Run
// with them (requeue) or reports them (dropQueued).
func (s *Session) takeQueued() []Queued {
	var out []Queued
	for _, c := range s.queue.drainAll() {
		out = append(out, Queued{Message: c.message, Source: c.source, number: c.number})
	}
	return out
}

// requeue puts messages taken from another Session's queues into this one's
// queues, in order, without Events: they were reported as queued already.
// They keep the order they had: they go into the Steer queue while it has
// room and then into the FollowUp queue, and a Run takes the Steer queue
// before the FollowUp queue. The queue limits apply; it returns the messages
// that did not fit.
func (s *Session) requeue(messages []Queued) (rest []Queued) {
	for _, m := range messages {
		if !s.putAgain(m.control()) {
			rest = append(rest, m)
		}
	}
	return rest
}

// putAgain puts one message of requeue in a queue that has room for it.
// [CONCURRENCY] the gate and the put are one step under run.mu, so a message never lands in a Session that closed.
func (s *Session) putAgain(c control) bool {
	s.run.mu.Lock()
	defer s.run.mu.Unlock()
	if !s.run.takes(c) {
		return false
	}
	if c.kind == kindNotice {
		return s.queue.add(c)
	}
	c.kind = kindSteer
	if s.queue.add(c) {
		return true
	}
	c.kind = kindFollowUp
	return s.queue.add(c)
}

// promptQueued is Prompt for a message a settled Run left queued, with which
// its host starts the next Run: the message is committed with the source it
// was queued under.
func (s *Session) promptQueued(ctx context.Context, queued Queued) (RunResult, error) {
	return s.runPrompt(ctx, queued.control())
}

// dropQueued reports messages that will not run: a message_dropped Event for
// each, with why.
func (s *Session) dropQueued(messages []Queued, why DropWhy) {
	for _, m := range messages {
		s.drop(newControl(m.Message, m.Source), why)
	}
}
