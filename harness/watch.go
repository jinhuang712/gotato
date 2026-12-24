package harness

import (
	"fmt"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/postoffice"
	"github.com/jinhuang712/gotato/runtime/host"
)

// watchBuffer is how many Events the watch of the Sessions may fall behind by.
const watchBuffer = 1024

// watch follows every Session's Events: a Run started or ended, a title the
// tool accepted, a Segment closed, a Session created or deleted, and a title
// stored.
func (h *Harness) watch() error {
	sub, err := h.runner.SubscribeInstance(h.ctx, core.SubscribeBuffer(watchBuffer), core.SubscribeFilter(h.watches))
	if err != nil {
		close(h.watched)
		return fmt.Errorf("harness: watch the sessions: %w", err)
	}
	go func() {
		defer close(h.watched)
		defer func() { _ = sub.Close() }()
		for {
			event, err := sub.Next(h.ctx)
			if err != nil {
				return
			}
			h.observe(event)
		}
	}()
	return nil
}

// watches reports whether the watch acts on event, so that the deltas of a reply
// do not fill its buffer.
func (h *Harness) watches(event core.Event) bool { return h.reactionTo(event) != nil }

// observe acts on one Event of the watch.
func (h *Harness) observe(event core.Event) {
	if react := h.reactionTo(event); react != nil {
		react()
	}
}

// reactionTo returns what the watch does on event, or nil when it does nothing.
func (h *Harness) reactionTo(event core.Event) func() {
	id := string(event.Head().SessionID)
	switch e := event.(type) {
	case core.ReplyEnded:
		return func() { h.seeTitle(id, e.Message) }
	case core.ToolResultCommitted:
		return func() { h.seeTitle(id, e.Message) }
	case core.RunStarted:
		return func() { h.runStarted(id, e.RunID) }
	case core.RunEnded:
		return func() { h.seeRunEnd(id, e) }
	case core.MessageCommitted:
		return func() { h.messageLeft(id, e.Message.ID, messageRead) }
	case core.MessageDropped:
		return func() { h.messageLeft(id, e.MessageID, fateOf(e)) }
	case core.SegmentClosed:
		return func() { h.noteClosed(id, e.Segment) }
	case core.SessionCreated:
		return func() { h.hub.send(contract.NoticeSessions) }
	case core.MetadataChanged:
		if e.Key == contract.SessionTitle {
			return func() { h.hub.send(contract.NoticeSessions) }
		}
	case host.SessionDeleted:
		return func() { h.onSessionDeleted(id, e.Time) }
	case core.EventsSkipped:
		return h.reconcileSkipped
	}
	return nil
}

// seeRunEnd settles what waited for the end of the Run.
func (h *Harness) seeRunEnd(id string, ended core.RunEnded) {
	// [LIVENESS] a call whose result never came holds no title past its Run.
	delete(h.titles, id)
	h.noteStop(ended)
	h.runEnded(id, ended.RunID)
	if h.isDraining() {
		return
	}
	h.work.Go(func() { h.reconcilePendingNotifies(id) })
	if ended.Status == core.RunStatusFailed {
		// A Run can fail since its provider ended the person's sign-in, which
		// the Clients still show.
		h.work.Go(func() { h.seeCatalog(h.setup()) })
	}
}

// fateOf is what became of a Message that left the queue uncommitted. A person
// who takes a report out of the queue has settled it, as one who read it.
func fateOf(dropped core.MessageDropped) messageFate {
	if dropped.Why == core.DropWhyWithdrawn {
		return messageRead
	}
	return messageDropped
}

// reconcileSkipped drops what the watch remembers of Events it may have missed.
// The Runs need nothing: their admissions end without the watch.
func (h *Harness) reconcileSkipped() {
	clear(h.titles)
	h.localDeletes.dropFinished()
	// [LIVENESS] a report whose Message left the queue unseen would count as waiting for good; one of a Session that runs is sent again at its Run's end.
	for _, parent := range h.reports.doubt() {
		if !h.isRunning(parent) && !h.isDraining() {
			h.work.Go(func() { h.reconcilePendingNotifies(parent) })
		}
	}
	h.hub.send(contract.NoticeSessions)
}

// onSessionDeleted cleans up after a Session that was deleted past the route, such
// as a helper of a deleted one.
func (h *Harness) onSessionDeleted(id string, deletedAt time.Time) {
	delete(h.titles, id)
	if h.localDeletes.takeEvent(id) {
		return
	}
	// [LIVENESS] beside the watch, which reads every Session: Config.Forget may be slow, and so may who makes a Session under the ID.
	h.letters.Go(func() {
		defer h.sessionLife.Lock(id)()
		if h.isMadeAnew(id, deletedAt) {
			h.hub.send(contract.NoticeSessions)
			return
		}
		h.cleanUpDeleted(id)
	})
}

// noteStop hands the post office the letter of a Run that was stopped, for
// the model of the Session's next Run, unless the Session went back past that
// Run. The watch calls it once for a Run's end, so a Run has one letter.
func (h *Harness) noteStop(ended core.RunEnded) {
	letter, stopped := postoffice.RunStopped(ended)
	if !stopped {
		return
	}
	done, claimed := h.sessions.claimStop(string(ended.SessionID), ended.RunID)
	if !claimed {
		return
	}
	// [LIVENESS] the letter is sent beside the watch: the runtime may hold it until the Session's next Run lets go, and the watch reads every Session.
	h.letters.Go(func() {
		defer close(done)
		// [LIMITATION] a letter the runtime refuses is lost while this Daemon lives; one its end cut off is written by the next Daemon (noteLostStop).
		_ = h.office.Send(h.ctx, letter)
	})
}
