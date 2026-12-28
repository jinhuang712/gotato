package harness

import (
	"fmt"
	"log"
	"strings"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/record"
)

// deliver gives the report of a background helper to its parent. The helper is
// marked notified once a Run began with the report or took it from the queue, so
// derived recovery sends one again that the parent never read.
func (h *Harness) deliver(one *report, status core.RunStatus, reply string) {
	if h.isDraining() {
		return
	}
	// [CONCURRENCY] the watch of the Run and a reconciliation both find it ended, so the second waits and sees what the first stored.
	defer h.reports.turns.Lock(one.helper)()
	if !h.reports.isDue(one) {
		return
	}
	unlock, err := h.lockReport(one.helper)
	if err != nil {
		log.Printf("harness: the report of session %s is not given now: %v", one.helper, err)
	}
	if unlock == nil {
		// [DATA-LOSS] the Daemon that has the lock may fail to give the report, so it stays owed here.
		h.reports.owe(one)
		return
	}
	// [CONCURRENCY] two Daemons can find the same report, so only one checks the mark and attempts delivery at a time.
	// A queued report is marked later, when the parent reads it.
	defer unlock()
	helper := h.reporterFacts(one.helper)
	switch {
	case helper.notified || helper.spawnMode == contract.SpawnModeDetach:
		h.reports.release(one)
		return
	case !h.mayReport(one.parent, helper):
		h.reports.owe(one)
		return
	}
	h.reports.hand(one, status, reply)
	body := trimCallbackBody(reply)
	if status == core.RunStatusCompleted && helper.spawnOutput == contract.SpawnOutputNone {
		body = "completed"
	}
	from := contract.Sender{Kind: contract.SenderHelper, ID: one.helper, Status: contract.SpawnStatus(status)}
	sent, err := h.sayFromAgent(h.ctx, one.parent, from, host.MessageKindSteer, body)
	h.reportSent(one, models.MessageID(sent.messageID), err)
}

// deliverFound is deliver for a helper whose Run was found to have ended.
func (h *Harness) deliverFound(helper, parent string, status core.RunStatus, reply string) {
	if !h.isDraining() {
		h.deliver(h.reports.take(helper, parent), status, reply)
	}
}

// messageLeft acts on a message that left the queue of the Session parent: a
// report that was read is marked, and one that was dropped is sent again.
func (h *Harness) messageLeft(parent string, message models.MessageID, fate messageFate) {
	one := h.reports.left(parent, message, fate)
	if one == nil {
		return
	}
	// [LIVENESS] the watch reads every Session, so no store is written and no Run started on it.
	h.work.Go(func() {
		if fate == messageRead {
			h.markNotified(one.helper)
			h.reports.release(one)
			return
		}
		status, reply := h.reports.reply(one)
		h.deliver(one, status, reply)
	})
}

// mayReport says whether a report may reach the parent now: not after a person
// stopped it, and the reports of a schedule only as often as the cap on
// autonomous activity lets them. Those of a spawn were counted as it started.
func (h *Harness) mayReport(parentID string, helper facts) bool {
	// [CONTRACT] a parent that cannot be read may have been stopped by a person, and is not woken: the report is not marked, so it is sent again.
	if stopped, err := h.isHumanStopped(h.ctx, parentID); stopped || err != nil && !isNotFound(err) {
		return false
	}
	scheduled := helper.spawnMode == contract.SpawnModeNotify && helper.spawnCall == ""
	return !scheduled || h.sessions.takeActivity(parentID)
}

// reportSent settles a report whose delivery answered with the message that
// carries it, or none when it started a Run, or with an error.
func (h *Harness) reportSent(one *report, message models.MessageID, err error) {
	fate := messageDropped
	switch {
	case err == nil && message != "":
		fate = h.reports.queued(one, message)
	case err == nil || isNotFound(err):
		fate = messageRead
	}
	switch {
	case fate == messageWaits:
		return
	case fate == messageRead:
		h.markNotified(one.helper)
		h.reports.release(one)
	case !h.isRunning(one.parent):
		h.reports.owe(one)
	}
	// A full queue took no more, or dropped it: the end of the parent's Run sends it again.
}

// reporterFacts are the facts of a helper that is about to report, as stored.
// They are those cached when its Record cannot be read, and none when it is
// gone: its parent still waits to hear that it ended.
func (h *Harness) reporterFacts(childID string) facts {
	f, err := h.readFacts(h.ctx, childID)
	if err != nil {
		f, _ = h.sessions.factsOf(childID)
	}
	return f
}

func (h *Harness) markNotified(childID string) {
	h.keep(childID, map[string]string{contract.SessionNotified: metadataTrue})
}

// giveUnread gives the Session parentID, one of whose Runs ended, the reports
// that did not reach it. This Daemon knows them all when it has looked at every
// Session and nobody else runs a helper. A look that failed is made good here,
// for every Session, so that the next Run that ends needs none. What is known
// here is given also when the look did not come across it.
func (h *Harness) giveUnread(parentID string) {
	if h.isDraining() {
		return
	}
	left, complete := h.reports.unread(parentID)
	if !complete || h.shared || h.peers.any() {
		lookFor := parentID
		if !complete {
			lookFor = ""
		}
		h.reconcilePendingNotifies(lookFor)
		// [DATA-LOSS] a look at a shared store that came to its end may have passed over one that is owed (allSessions).
		left, _ = h.reports.unread(parentID)
	}
	for _, one := range left {
		h.retryReport(one)
	}
}

// retryReport checks the helper's current record before retrying delivery.
// Another Daemon may already have delivered it or detached the helper.
func (h *Harness) retryReport(one *report) {
	if h.isDraining() || h.isRunning(one.helper) {
		return
	}
	rec, err := h.openRecord(h.ctx, one.helper)
	switch {
	case isNotFound(err):
		h.reports.release(one)
	case err != nil:
		// The next Run of the parent will retry.
		log.Printf("harness: the report of session %s is not known: %v", one.helper, err)
	case !readMetadata(rec.Metadata()).owesReport():
		h.reports.release(one)
	default:
		h.reportEnded(rec.Info())
	}
}

// reconcilePendingNotifies gives the Session parentID, or every Session when that
// is empty, the reports it is still to get: one of each background helper whose
// Run nobody runs any more, whichever Daemon ran it. It looks at every Session,
// as this Daemon starts and once another Daemon is gone.
func (h *Harness) reconcilePendingNotifies(parentID string) {
	if h.isDraining() {
		return
	}
	// What another Daemon runs now is left to that one.
	h.look(h.ctx)
	gone := h.reports.goneSoFar()
	for info, err := range h.allSessions(h.ctx) {
		if err != nil {
			// The next Run that ends, or the next Daemon, looks again.
			log.Printf("harness: the reports that are still to deliver are not all known: %v", err)
			return
		}
		switch helper := readMetadata(info.Metadata); {
		case !helper.owesReport():
			h.reports.settled(info.ID)
		case parentID == "" || helper.parent == parentID:
			h.reportEnded(info)
		}
	}
	if parentID == "" {
		h.reports.lookedFor(gone)
	}
}

// reportEnded gives the report of a background helper that was not given yet, once
// its Run is over.
func (h *Harness) reportEnded(info record.Info) {
	helper := readMetadata(info.Metadata)
	if !helper.owesReport() {
		return
	}
	// [DATA-LOSS] one that cannot be given now, as its helper is at work or cannot be read, stays owed: a Run that ends later asks for those held here alone.
	h.reports.take(info.ID, helper.parent)
	if h.isRunning(info.ID) || h.runElsewhere(helper.parent).socket != "" {
		// The one that runs the parent looks for the report as that Run ends.
		return
	}
	if info.LastRun == nil {
		if info = h.endLeftRun(info.ID); info.LastRun == nil {
			return
		}
	}
	// [LIVENESS] a Daemon that crashed may have left a Run of the parent too, which keeps it from being woken until that is settled (settledAtLast).
	h.settle(h.ctx, helper.parent)
	body := info.LastReply
	if body == "" && info.LastRun.Error != "" {
		body = fmt.Sprintf("Run ended with %s: %s", info.LastRun.Status, info.LastRun.Error)
	}
	h.deliverFound(info.ID, helper.parent, info.LastRun.Status, body)
}

// endLeftRun ends the Run of a Session that nobody runs any more, and returns the
// Session as it is then. It has no last Run while another Daemon runs it, or may
// still do so by the store.
func (h *Harness) endLeftRun(id string) record.Info {
	if h.runElsewhere(id).socket != "" {
		return record.Info{}
	}
	h.settle(h.ctx, id)
	rec, err := h.openRecord(h.ctx, id)
	if err != nil {
		return record.Info{}
	}
	return rec.Info()
}

// settledAtLast gives the reports that waited for the last holder of the Session
// to lapse: the Session's own, and those it is to get.
func (h *Harness) settledAtLast(id string) {
	h.reconcilePendingNotifies(id)
	if h.isDraining() {
		return
	}
	if rec, err := h.openRecord(h.ctx, id); err == nil {
		h.reportEnded(rec.Info())
	}
}

func trimCallbackBody(text string) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return "(no output)"
	}
	if len(text) <= maxCallbackBytes {
		return text
	}
	return cutBytes(text, maxCallbackBytes) + "\n...[truncated; inspect child session for full transcript]"
}
