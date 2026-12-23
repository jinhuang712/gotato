package core

import (
	"context"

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
// to the front of the queue, so the end of the Run drops it (run_ended) or,
// under withQueueHandoff, takeQueued returns it. The one message whose commit
// failed is dropped with commit_failed, since it would fail again.
func (a *Session) Steer(ctx context.Context, message models.Message) error {
	return a.enqueueControl(ctx, message, "Steer", MessageSourceSteer)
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
func (a *Session) Interrupt(ctx context.Context, message models.Message) error {
	if !a.inRun() {
		return runtimeError(models.CodeInvalidState, "Interrupt", "no Run is in flight", nil)
	}
	if err := a.enqueueControl(ctx, message, "Interrupt", MessageSourceInterrupt); err != nil {
		return err
	}
	a.run.mu.Lock()
	defer a.run.mu.Unlock()
	// The Message may have been consumed already, at a boundary that fell
	// between the queueing and this check.
	if r := a.run.current; r != nil && r.callCancel != nil && a.queue.interrupting() {
		r.callCancel()
	}
	return nil
}

// inRun reports whether a Run is in flight.
func (a *Session) inRun() bool {
	a.run.mu.Lock()
	defer a.run.mu.Unlock()
	return a.run.current != nil
}

// FollowUp supplies the continuation to use where the Run would otherwise
// settle. It is not a general external request queue: the buffer is bounded
// and belongs to this Session. ctx and a nil result mean what they mean for
// Steer.
func (a *Session) FollowUp(ctx context.Context, message models.Message) error {
	return a.enqueueControl(ctx, message, "FollowUp", MessageSourceFollowUp)
}

// withdraw takes back a Steer or a FollowUp that still waits, and returns it:
// no Run will take it, and its message_dropped says withdrawn. It fails with
// invalid_state when no such message waits, because a Run took it already or
// it was dropped. An Interrupt takes effect as it is sent, so it cannot be
// withdrawn.
func (a *Session) withdraw(id models.MessageID) (models.Message, error) {
	queued, ok := a.queue.withdraw(id)
	if !ok {
		return models.Message{}, runtimeError(models.CodeInvalidState, "Withdraw", "the message does not wait", nil)
	}
	_ = a.dropAfterQueued(id, queued.source, DropWhyWithdrawn, nil)
	return queued.message, nil
}

func (a *Session) enqueueControl(ctx context.Context, message models.Message, operation string, source MessageSource) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := validateControlMessage(message, operation); err != nil {
		return err
	}
	if err := a.admissionError(operation); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return notRunBeforeAdmission(err, operation)
	}
	message = message.Clone()
	if message.ID == "" {
		message.ID = models.MessageID(nextID("message"))
	}
	reject := func(why RejectWhy, err error) error {
		// [LIMITATION] the message_rejected is best effort: the caller already gets the error.
		_ = a.write(ctx, MessageRejected{Header: a.nowHeader(), MessageID: message.ID, Source: source, Why: why})
		return err
	}
	if err := controlSizeError(a.def.limits, message, operation); err != nil {
		return reject(RejectWhyTooLarge, err)
	}
	// The place is reserved before message_queued is written, so a message
	// that is reported queued is never refused for want of room.
	if !a.queue.reserve(kindOf(source)) {
		return reject(RejectWhyQueueFull, runtimeError(models.CodeLimitExceeded, operation, operation+" buffer is full", nil))
	}
	// The message is written as queued before it can be committed, so the
	// Record never shows a commit with no queueing.
	if err := a.write(ctx, MessageQueued{Header: a.nowHeader(), MessageID: message.ID, Source: source}); err != nil {
		a.queue.release(kindOf(source))
		if ctxErr := ctx.Err(); ctxErr != nil {
			return runtimeError(codeForContext(ctxErr), operation, operation+" context ended while queueing", ctxErr)
		}
		return err
	}
	switch a.fillControl(control{message: message, source: source, kind: kindOf(source)}) {
	case sentControl:
		return nil
	case controlRunEnded:
		return a.dropAfterQueued(message.ID, source, DropWhyRunEnded, runtimeError(models.CodeInvalidState, operation, "the Run ended before the message was taken", nil))
	case controlSessionClosed:
		return a.dropAfterQueued(message.ID, source, DropWhySessionClosed, runtimeError(models.CodeSessionClosed, operation, "Session is closed", nil))
	}
	return nil
}

// controlOutcome says what became of a message offered to a queue.
type controlOutcome int

const (
	sentControl controlOutcome = iota
	controlRunEnded
	controlSessionClosed
)

// controlGate says whether a message may be put in the queue now, or why not.
// The write of message_queued waits for the Session's write lock, so the Run
// may have begun to end, or the Session to close, since the caller was
// admitted. Both are checked in the step that puts the message in: a Run that
// is ending has dropped its queue already or is about to, and a Session whose
// last drop pass is done takes no more. A message put in before either is
// dropped by that pass. A Run that leaves its queue for the host
// (withQueueHandoff) keeps what arrives as it ends. The caller holds run.mu.
func (a *Session) controlGate() controlOutcome {
	if r := a.run.current; r != nil && r.ending && !r.keeps {
		return controlRunEnded
	}
	return sentControl
}

// interruptGate is controlGate for an Interrupt, which needs a Run in flight:
// one that finds the Run over is refused, since it would otherwise cancel the
// first model call of the next Run. The caller holds run.mu.
func (a *Session) interruptGate() controlOutcome {
	if a.run.current == nil {
		return controlRunEnded
	}
	return a.controlGate()
}

// gateFor is the gate of queued: interruptGate for an Interrupt, controlGate
// for any other message. The caller holds run.mu.
func (a *Session) gateFor(queued control) controlOutcome {
	if queued.source == MessageSourceInterrupt {
		return a.interruptGate()
	}
	return a.controlGate()
}

// fillControl puts a message in the place reserved for it, once its
// message_queued is written. A message that is not put in gives the place back.
// [CONCURRENCY] the gate and the fill run under run.mu, so a message is never queued after the last drop pass or into the next Run.
func (a *Session) fillControl(queued control) controlOutcome {
	a.run.mu.Lock()
	defer a.run.mu.Unlock()
	if outcome := a.gateFor(queued); outcome != sentControl {
		a.queue.release(queued.kind)
		return outcome
	}
	if !a.queue.fill(queued) {
		return controlSessionClosed
	}
	return sentControl
}

// dropAfterQueued closes a message_queued that was written and whose message
// no queue took: it writes the message_dropped, and returns err.
func (a *Session) dropAfterQueued(id models.MessageID, source MessageSource, why DropWhy, err error) error {
	// [LIMITATION] the message_dropped is best effort: the caller already gets err.
	_ = a.write(context.Background(), MessageDropped{Header: a.nowHeader(), MessageID: id, Source: source, Why: why})
	return err
}

// withQueueHandoff makes the Session keep the messages (Steer, FollowUp,
// Interrupt) still queued when a Run completes or fails, instead of dropping
// them at its end, so the host can take them with takeQueued and start the
// next Run with them. A Run that is canceled, or ends on its deadline, still
// drops them. A message a failed Run took and did not commit counts as still
// queued, and is kept too. A host that sets it must call takeQueued, or
// dropQueued, after every Run; Close drops what is left (message_dropped,
// session_closed).
func withQueueHandoff() SessionOption {
	return func(c *sessionConfig) error {
		if err := c.once("WithQueueHandoff"); err != nil {
			return err
		}
		c.handoff = true
		return nil
	}
}

// keepsQueued says whether a Run that ends with status leaves its queues for
// the host.
func (a *Session) keepsQueued(status RunStatus) bool {
	return a.host.handoff && (status == RunStatusCompleted || status == RunStatusFailed)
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

// takeQueued removes and returns the messages that wait in the Steer and
// FollowUp queues, in the order they were accepted. It is for a host that set
// withQueueHandoff, between Runs: it takes them without a drop Event, and the
// host starts the next Run with them (requeue) or reports them (dropQueued).
func (a *Session) takeQueued() []Queued {
	var out []Queued
	for _, queued := range a.queue.drain(true) {
		out = append(out, Queued{Message: queued.message, Source: queued.source, number: queued.number})
	}
	return out
}

// requeue puts messages taken from another Session's queues into this one's
// queues, in order, without Events: they were reported as queued already. An
// Interrupt becomes a Steer, since no model call is in flight to cut short.
// They keep the order they had: they go into the Steer queue while it has
// room and then into the FollowUp queue, and a Run takes the Steer queue
// before the FollowUp queue. The queue limits apply; it returns the messages
// that did not fit.
func (a *Session) requeue(messages []Queued) (rest []Queued) {
	for _, m := range messages {
		source := m.Source
		if source == MessageSourceInterrupt {
			source = MessageSourceSteer
		}
		queued := control{message: m.Message, source: source, kind: kindSteer, number: m.number}
		if source == MessageSourceNotice {
			queued.kind = kindNotice
		}
		// [CONCURRENCY] the gate and the put are one step under run.mu, so a message never lands in a Session that closed.
		a.run.mu.Lock()
		put := a.controlGate() == sentControl && a.queue.add(queued)
		if !put && queued.kind == kindSteer && a.controlGate() == sentControl {
			queued.kind = kindFollowUp
			put = a.queue.add(queued)
		}
		a.run.mu.Unlock()
		if !put {
			rest = append(rest, m)
		}
	}
	return rest
}

// dropQueued reports messages that will not run: a message_dropped Event for
// each, with why.
func (a *Session) dropQueued(messages []Queued, why DropWhy) {
	for _, m := range messages {
		// [LIMITATION] the message_dropped is best effort: nobody waits for it, and one the Journal refuses leaves its message_queued open in the Record.
		_ = a.write(context.Background(), MessageDropped{Header: a.nowHeader(), MessageID: m.Message.ID, Source: m.Source, Why: why})
	}
}

// consumeControl commits items, the control Messages that apply at this
// boundary. It runs inside the Session execution unit, so committing them
// keeps the Session goroutine as the only mutation authority for the
// transcript.
//
// Notices wait in the same queue and go in with them, in the order they
// arrived. A notice never keeps a Run going: at settlement they are committed
// only when a Steer or FollowUp is, and otherwise wait for the next Run.
func (r *run) consumeControl(items *lease) (bool, *models.RuntimeError) {
	// [DATA-LOSS] a message taken and not committed goes back to the queue, whatever stops the commits.
	defer items.putBack()
	injected := false
	for _, item := range items.items {
		if item.source == MessageSourceNotice {
			if err := r.commitNotice(item, items); err != nil {
				return injected, err
			}
			continue
		}
		if err := r.commitContinuation(item, items); err != nil {
			return injected, err
		}
		injected = true
	}
	return injected, nil
}

// commitContinuation commits the Message of item, a control Message the Loop
// continues with, and stores its MessageCommitted with the source that
// produced it. taken is the lease the Message was taken under.
func (r *run) commitContinuation(item control, taken *lease) *models.RuntimeError {
	message, err := r.commitTaken(item, taken)
	if err != nil {
		return err
	}
	r.s.stage(MessageCommitted{Header: r.header(), Message: message, Source: item.source})
	return r.flush()
}

// commitTaken commits the Message of item to the Transcript, settles its lease
// and returns the Message as it was committed. The caller stages the Event that
// carries it.
func (r *run) commitTaken(item control, taken *lease) (models.Message, *models.RuntimeError) {
	message := item.message
	if message.ID == "" {
		message.ID = models.MessageID(nextID("message"))
	}
	message.RunID = r.id
	if err := r.s.commitMessage(message); err != nil {
		r.dropUncommitted(message.ID, item.source, taken)
		return models.Message{}, err
	}
	taken.done()
	return message.Clone(), nil
}

// dropUncommitted stores the MessageDropped of a taken message that cannot be
// committed, and settles it: it would fail again in the next Run, so it does
// not go back to the queue. taken is nil for a message that never waited.
// [FAILURE-CLASS] a message whose commit failed is dropped, not put back, or every Run that takes it fails on it.
func (r *run) dropUncommitted(id models.MessageID, source MessageSource, taken *lease) {
	if taken == nil {
		return
	}
	r.s.stage(MessageDropped{Header: r.header(), MessageID: id, Source: source, Why: DropWhyCommitFailed})
	taken.done()
}

// discardControl drops control Messages left over when a Run reaches its
// terminal Event, and stores a MessageDropped for each. Nothing may continue
// after RunEnded, so a leftover control Message must not silently reappear
// inside the next Run.
func (r *run) discardControl() {
	for _, queued := range r.s.queue.drain(false) {
		r.s.stage(MessageDropped{Header: r.header(), MessageID: queued.message.ID, Source: queued.source, Why: DropWhyRunEnded})
	}
}
