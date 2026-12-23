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
	defer h.reports.turns.lock(one.helper)()
	if !h.reports.isDue(one) {
		return
	}
	helper := h.reporterFacts(one.helper)
	if helper.notified || helper.spawnMode == contract.SpawnModeDetach || !h.mayReport(one.parent, helper) {
		h.reports.release(one)
		return
	}
	h.reports.hand(one, status, reply)
	body := trimCallbackBody(reply)
	if status == core.RunStatusCompleted && helper.spawnOutput == contract.SpawnOutputNone {
		body = "completed"
	}
	message, _, err := h.sayFromAgent(h.ctx, one.parent, host.MessageKindSteer, contract.FormatSpawnCallback(one.helper, contract.SpawnStatus(status), body))
	h.reportSent(one, models.MessageID(message), err)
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
	case h.isRunning(one.parent):
		// A full queue took no more, or dropped it: the end of the parent's Run sends it again.
		return
	}
	h.reports.release(one)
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

// reconcilePendingNotifies scans for completed notify children whose parent
// matches parentID (or all parents when parentID is empty) and delivers any
// that have not yet been marked notified.
func (h *Harness) reconcilePendingNotifies(parentID string) {
	if h.isDraining() {
		return
	}
	for info, err := range h.allSessions(h.ctx) {
		if err != nil {
			// The next Run of the parent that ends, or the next Daemon, looks again.
			log.Printf("harness: the reports that are still to deliver are not all known: %v", err)
			return
		}
		h.maybeReconcileNotify(info, parentID)
	}
}

func (h *Harness) maybeReconcileNotify(info record.Info, filterParent string) {
	helper := readMetadata(info.Metadata)
	if helper.spawnMode != contract.SpawnModeNotify || helper.notified {
		return
	}
	parent := helper.parent
	if parent == "" || (filterParent != "" && parent != filterParent) {
		return
	}
	if info.LastRun == nil || h.isRunning(info.ID) {
		return
	}
	body := info.LastReply
	if body == "" && info.LastRun.Error != "" {
		body = fmt.Sprintf("Run ended with %s: %s", info.LastRun.Status, info.LastRun.Error)
	}
	h.deliverFound(info.ID, parent, info.LastRun.Status, body)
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
