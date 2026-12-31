package core

import "github.com/jinhuang712/gotato/models"

// commit is the one way a Message gets into the Transcript. It makes the
// Message the Run's, appends it under the Session's limits, and stages the Event
// that says so, which event builds from the Message as it was committed. The
// next flush stores it.
func (r *run) commit(message models.Message, event func(Header, models.Message) Event) *models.RuntimeError {
	return r.commitWithin(r.s.def.limits, message, event)
}

// commitWithin is commit under limits, which only the closing results of a Run
// choose (closeOpenCalls).
func (r *run) commitWithin(limits Limits, message models.Message, event func(Header, models.Message) Event) *models.RuntimeError {
	message = r.own(message)
	if failure := r.s.history.commit(limits, message); failure != nil {
		return failure
	}
	r.s.stage(event(r.header(), message.Clone()))
	return nil
}

// own makes message one of the Run, with an ID when it has none.
func (r *run) own(message models.Message) models.Message {
	message = withID(message)
	message.RunID = r.id
	return message
}

// withID gives message an ID when it has none.
func withID(message models.Message) models.Message {
	if message.ID == "" {
		message.ID = newMessageID()
	}
	return message
}

func newMessageID() models.MessageID { return models.MessageID(nextID("message")) }

// commitPrompt commits the message the Run starts with, if there is one. The
// write that follows stores it.
func (r *run) commitPrompt() *models.RuntimeError {
	if r.prompt == nil {
		return nil
	}
	if failure := r.commit(r.prompt.message, r.prompt.committed); failure != nil {
		return failure
	}
	r.prompt = nil
	return nil
}

// commitNow commits a message that never waited, and stores it.
func (r *run) commitNow(c control) *models.RuntimeError {
	if failure := r.commit(c.message, c.committed); failure != nil {
		return failure
	}
	return r.flush()
}

// say commits a notice of Gotato's own, which the Event numbered cause brought
// about.
func (r *run) say(notice models.Message, cause uint64) *models.RuntimeError {
	notice.Notice.CausedBy = cause
	return r.commitNow(newControl(notice, MessageSourceNotice))
}

// commitTaken commits the messages the Run took from the queue, each with its
// Event, in the order they were accepted. It reports whether one of them keeps
// the Run going, which a notice never does.
func (r *run) commitTaken(taken *lease) (injected bool, failure *models.RuntimeError) {
	// [DATA-LOSS] a message taken and not committed goes back to the queue, whatever stops the commits.
	defer taken.putBack()
	for _, c := range taken.items {
		failure := r.commit(c.message, c.committed)
		if failure != nil {
			// [FAILURE-CLASS] a message whose commit failed is dropped, not put back, or every Run that takes it fails on it.
			r.s.stage(c.dropped(r.header(), DropWhyCommitFailed))
		}
		taken.done()
		if failure == nil {
			failure = r.flush()
		}
		if failure != nil {
			return injected, failure
		}
		injected = injected || c.source != MessageSourceNotice
	}
	return injected, nil
}

// commitQueuedNotices commits every notice that waits, right before a model
// call.
func (r *run) commitQueuedNotices() *models.RuntimeError {
	_, failure := r.commitTaken(r.s.inbox.takeNotices())
	return failure
}

// boundary is the safe boundary between two Turns: Steer applies, and FollowUp
// waits for the settlement.
func (r *run) boundary() *models.RuntimeError {
	_, failure := r.takeFrom(r.s.inbox.takeBetweenTurns)
	return failure
}

// takeFrom commits the messages that take leases at a safe boundary, and
// reports whether one of them keeps the Run going.
// [DATA-LOSS] cancellation is checked before the lease is taken, so a queued message is never committed to a Run that is already ending.
func (r *run) takeFrom(take func() *lease) (injected bool, failure *models.RuntimeError) {
	if failure := contextFailure(r.ctx, "continuation"); failure != nil {
		return false, failure
	}
	return r.commitTaken(take())
}

// dropPrompt stages the MessageDropped of the message the Run was to start with
// when it waited before and the Run ends without it. A prompt that never waited
// has no Event to close.
func (r *run) dropPrompt() {
	if r.prompt != nil && r.prompt.number != 0 {
		r.s.stage(r.prompt.dropped(r.header(), DropWhyRunFailed))
	}
}

// dropWaiting stages the MessageDropped of each message that waits as the Run
// reaches its end. Nothing may continue after RunEnded, so a leftover message
// must not silently reappear inside the next Run. A notice waits on.
func (r *run) dropWaiting() {
	for _, c := range r.s.inbox.drain(isMessage) {
		r.s.stage(c.dropped(r.header(), DropWhyRunEnded))
	}
}
