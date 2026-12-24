package core

import (
	"context"
	"errors"

	"github.com/jinhuang712/gotato/models"
)

// Steer delivers guidance for the Run in flight. The Session commits it at the
// next Turn boundary; it never interrupts the current Model or Tool work. A
// Steer that arrives where the Run would settle keeps the Run going for one
// more Turn rather than being dropped. Its way into the Session is reported
// as Events: MessageQueued, and then MessageCommitted, or MessageDropped when
// the Run ends first, or MessageRejected when the queue is full. A Steer that
// reaches a Run already writing its end, or a Session that closed meanwhile,
// is dropped (run_ended, session_closed) and fails with invalid_state or
// session_closed, so a nil error never leaves a message nobody will take.
//
// ctx bounds the write of MessageQueued to the Record, and nothing after it.
// A nil error means the message is queued in this Instance's memory: if the
// Instance dies before the Run commits or drops it, the Record holds a
// message_queued with no closing Event, and the message is lost.
//
// A message the Run took and could not commit is still queued: it goes back
// to its place in the queue, so the end of the Run drops it (run_ended) or,
// under withInbox, the next Run takes it. The one message whose commit
// failed is dropped with commit_failed, since it would fail again.
func (s *Session) Steer(ctx context.Context, message models.Message) error {
	return s.queueMessage(ctx, "Steer", newControl(message, MessageSourceSteer))
}

// Interrupt delivers a Message that cuts the model call in flight short. The
// call is canceled, the text it had sent is kept as a Cut-off reply, and the
// Message starts the next Turn of the same Run. A Tool in flight is not
// canceled: it finishes, and the Message follows its result at the Turn
// boundary, as a Steer does. It shares the Steer queue and its limit
// (MaxSteerMessages), and is reported by the same Events, with the source
// MessageSourceInterrupt. It fails with invalid_state when no Run is in
// flight, or when the Run ends before the Interrupt reaches its queue.
// ctx and a nil result mean what they mean for Steer.
func (s *Session) Interrupt(ctx context.Context, message models.Message) error {
	return s.cutIn(ctx, newControl(message, MessageSourceInterrupt))
}

// cutIn queues c and cancels the model call in flight.
func (s *Session) cutIn(ctx context.Context, c control) error {
	if !s.inRun() {
		return runtimeError(models.CodeInvalidState, "Interrupt", "no Run is in flight", nil)
	}
	if err := s.queueMessage(ctx, "Interrupt", c); err != nil {
		return err
	}
	s.run.mu.Lock()
	defer s.run.mu.Unlock()
	// The Message may have been consumed already, at a boundary that fell
	// between the queueing and this check.
	if r := s.run.current; r != nil && r.callCancel != nil && s.inbox.interrupting() {
		r.callCancel()
	}
	return nil
}

// inRun reports whether a Run is in flight.
func (s *Session) inRun() bool {
	s.run.mu.Lock()
	defer s.run.mu.Unlock()
	return s.run.current != nil
}

// FollowUp supplies the continuation to use where the Run would otherwise
// settle. It is not a general external request queue: the buffer is bounded
// and belongs to this Session. ctx and a nil result mean what they mean for
// Steer.
func (s *Session) FollowUp(ctx context.Context, message models.Message) error {
	return s.queueMessage(ctx, "FollowUp", newControl(message, MessageSourceFollowUp))
}

// sendFor is Steer, FollowUp or Interrupt, as source says, for a request to the
// host. The Events of the message name the request, and so does the Run that it
// starts when the Run in flight leaves it.
func (s *Session) sendFor(ctx context.Context, message models.Message, source MessageSource, request string) error {
	c := newControl(message, source)
	c.request = request
	switch source {
	case MessageSourceInterrupt:
		return s.cutIn(ctx, c)
	case MessageSourceFollowUp:
		return s.queueMessage(ctx, "FollowUp", c)
	}
	return s.queueMessage(ctx, "Steer", c)
}

// queueMessage accepts a message of the user.
func (s *Session) queueMessage(ctx context.Context, operation string, c control) error {
	if err := validateUserMessage(c.message, operation); err != nil {
		return err
	}
	_, err := s.accept(ctx, operation, c)
	return err
}

// accept is the one way a message begins to wait, whatever its kind: a Steer,
// an Interrupt, a FollowUp or a notice, whose form the caller has checked. It
// ends in one of three ways, and the Record has an Event for each: the message
// is refused, or it waits, or its Run or its Session ended meanwhile and it is
// dropped. It returns the number of the Event that says that it waits.
func (s *Session) accept(ctx context.Context, operation string, c control) (uint64, error) {
	if err := s.life.admissionError(operation); err != nil {
		return 0, err
	}
	if err := ctx.Err(); err != nil {
		return 0, notRunBeforeAdmission(err, operation)
	}
	c.message = withID(c.message.Clone())
	if err := controlSizeError(s.def.limits, c.message, operation); err != nil {
		return 0, s.reject(ctx, c, RejectWhyTooLarge, err)
	}
	// The place is reserved before the message is written as queued, so a
	// message that is reported queued is never refused for want of room.
	if !s.inbox.reserve(c.kind) {
		return 0, s.reject(ctx, c, RejectWhyQueueFull, runtimeError(models.CodeLimitExceeded, operation, "too many messages are waiting", nil))
	}
	// [CONTRACT] the message is written as queued before it can be committed, so the Record never shows a commit with no queueing.
	queued := c.queued(s.nowHeader())
	written, failure := s.writeEvents(ctx, []Event{queued})
	if failure != nil {
		s.inbox.release(c.kind)
		return 0, failure
	}
	c.number = numberOf(written, queued.Kind())
	if why := s.place(c); why != "" {
		s.drop(c, why)
		return 0, droppedError(operation, why)
	}
	return c.number, nil
}

// reject reports a message that never waits, and returns err, which says why, as an
// error of a request that did not run.
func (s *Session) reject(ctx context.Context, c control, why RejectWhy, err error) error {
	if refused, ok := errors.AsType[*models.RuntimeError](err); ok {
		refused.NotRun = true
	}
	// [LIMITATION] the message_rejected is best effort: the caller already gets the error.
	_ = s.write(ctx, c.rejected(s.nowHeader(), why))
	return err
}

// drop reports a message that waited, or was reported to, and that no Run will
// take.
func (s *Session) drop(c control, why DropWhy) {
	// [LIVENESS] a Journal that does not answer cannot hold Close, which drops what still waits.
	ctx, cancel := finalContext(context.Background())
	defer cancel()
	// [LIMITATION] the message_dropped is best effort: nobody waits for it, and one the Journal refuses leaves its message_queued open in the Record.
	_ = s.write(ctx, c.dropped(s.nowHeader(), why))
}

// droppedError is the error of an operation whose message was dropped as it
// arrived.
func droppedError(operation string, why DropWhy) *models.RuntimeError {
	if why == DropWhySessionClosed {
		return runtimeError(models.CodeSessionClosed, operation, "Session is closed", nil)
	}
	return runtimeError(models.CodeInvalidState, operation, "the Run ended before the message was taken", nil)
}

// place puts a message in the place reserved for it, once it is written as
// queued, or gives the place back and says why no Run will take it.
// [CONCURRENCY] the gate and the fill run under run.mu, so a message is never queued after the last drop pass or into the next Run.
func (s *Session) place(c control) DropWhy {
	s.run.mu.Lock()
	defer s.run.mu.Unlock()
	switch {
	case s.run.sealed:
		s.inbox.release(c.kind)
		return DropWhySessionClosed
	case !s.run.takes(c):
		s.inbox.release(c.kind)
		return DropWhyRunEnded
	}
	s.inbox.fill(c)
	return ""
}

// seal says that the Session takes no message more.
// [DATA-LOSS] it runs before the last drain of the inbox, so no message is queued behind that where nobody looks.
func (s *Session) seal() {
	s.run.mu.Lock()
	defer s.run.mu.Unlock()
	s.run.sealed = true
}

// takes reports whether c may wait now. The write of its Event waits for the
// Session's write lock, so the Run may have begun to end since the caller was
// admitted. A Run that is ending has dropped its queue already or is about to,
// unless it leaves the queue for the host (withInbox). An Interrupt needs
// a Run in flight: one that finds it over would cancel the first model call of
// the next. A notice waits for the next Run in any case. The caller holds mu.
func (s *sessionRun) takes(c control) bool {
	r := s.current
	switch {
	case c.kind == kindNotice:
		return true
	case r == nil:
		return c.source != MessageSourceInterrupt
	}
	return !r.ending || r.keeps
}

// withdraw takes back a Steer or a FollowUp that still waits, and returns it:
// no Run will take it, and its message_dropped says withdrawn. It fails with
// invalid_state when no such message waits, because a Run took it already or
// it was dropped. An Interrupt takes effect as it is sent, so it cannot be
// withdrawn.
func (s *Session) withdraw(id models.MessageID) (models.Message, error) {
	c, ok := s.inbox.withdraw(id)
	if !ok {
		return models.Message{}, runtimeError(models.CodeInvalidState, "Withdraw", "the message does not wait", nil)
	}
	s.drop(c, DropWhyWithdrawn)
	return c.message, nil
}
