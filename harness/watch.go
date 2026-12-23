package harness

import (
	"fmt"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/postoffice"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

// watchBuffer is how many Events the watch of the Sessions may fall behind by.
const watchBuffer = 1024

// whyWithdrawn is the why of a queued message that a person took back.
const whyWithdrawn = "withdrawn"

// watchEvent selects only the Instance events observe consumes so high-volume
// streaming deltas never fill or overflow the watch buffer.
func watchEvent(event core.Event) bool {
	switch event.(type) {
	case core.ReplyEnded, core.ToolResultCommitted, core.RunStarted, core.RunEnded,
		core.SegmentClosed, core.SessionCreated, core.MetadataChanged, host.SessionDeleted,
		core.MessageCommitted, core.MessageDropped:
		return true
	default:
		return false
	}
}

// watch follows every Session's Events: a Run started or ended, a title the
// tool accepted, a Segment closed, a Session created or deleted, and a title
// stored.
func (h *Harness) watch() error {
	sub, err := h.runner.SubscribeInstance(h.ctx, core.SubscribeBuffer(watchBuffer), core.SubscribeFilter(watchEvent))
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

// observe acts on one Event of the watch.
func (h *Harness) observe(event core.Event) {
	id := string(event.Head().SessionID)
	switch e := event.(type) {
	case core.ReplyEnded:
		h.seeTitle(id, e.Message)
	case core.ToolResultCommitted:
		h.seeTitle(id, e.Message)
	case core.RunStarted:
		h.runStarted(id, e.RunID)
	case core.RunEnded:
		// [LIVENESS] a call whose result never came holds no title past its Run.
		delete(h.titles, id)
		h.noteStop(e)
		h.runEnded(id, e.RunID)
		if !h.isDraining() {
			h.orch.wg.Go(func() { h.reconcilePendingNotifies(id) })
		}
	case core.MessageCommitted:
		h.messageLeft(id, e.Message.ID, messageRead)
	case core.MessageDropped:
		fate := messageDropped
		if e.Why == whyWithdrawn {
			// A person who takes a report out of the queue has settled it.
			fate = messageRead
		}
		h.messageLeft(id, e.MessageID, fate)
	case core.SegmentClosed:
		h.noteClosed(id, e.Segment)
	case core.SessionCreated:
		h.hub.send(contract.NoticeSessions)
	case core.MetadataChanged:
		if e.Key == contract.SessionTitle {
			h.hub.send(contract.NoticeSessions)
		}
	case host.SessionDeleted:
		h.onSessionDeleted(id, e.Time)
	case core.EventsSkipped:
		h.reconcileSkipped()
	}
}

// reconcileSkipped drops ephemeral watcher state and clears any running marker
// whose Run admission already finished, so a skipped run_ended can never leave
// a Session permanently wedged as running.
func (h *Harness) reconcileSkipped() {
	clear(h.titles)
	h.localDeletes.dropFinished()
	h.ledger.clearUnadmitted()
	// [LIVENESS] a report whose Message left the queue unseen would count as waiting for good; one of a Session that runs is sent again at its Run's end.
	for _, parent := range h.orch.doubtReports() {
		if !h.isRunning(parent) && !h.isDraining() {
			h.orch.wg.Go(func() { h.reconcilePendingNotifies(parent) })
		}
	}
	h.hub.send(contract.NoticeSessions)
}

func (h *Harness) onSessionDeleted(id string, deletedAt time.Time) {
	delete(h.titles, id)
	if h.deletionAlreadyHandledOrSuperseded(id, deletedAt) {
		h.hub.send(contract.NoticeSessions)
		return
	}
	h.forget(id)
	h.orch.forget(id)
	// [LIVENESS] run cleanup off the watch goroutine so slow subprocesses or stores never stall event delivery.
	h.letters.Go(func() { h.stopTasksOf(h.ctx, id) })
	if h.cfg.Forget != nil {
		h.letters.Go(func() { h.cfg.Forget(models.SessionID(id)) })
	}
	h.scheduleSweeps()
	h.hub.send(contract.NoticeSessions)
}

// noteStop hands the post office the letter of a Run that was stopped, for
// the model of the Session's next Run, unless the Session went back past that
// Run. The watch calls it once for a Run's end, so a Run has one letter.
func (h *Harness) noteStop(ended core.RunEnded) {
	letter, stopped := postoffice.RunStopped(ended)
	if !stopped {
		return
	}
	done, claimed := h.ledger.claimStop(string(ended.SessionID), ended.RunID)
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
