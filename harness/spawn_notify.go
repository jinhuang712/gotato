package harness

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/record"
)

// expectReport counts one more report of childID on its way to the Session
// parentID.
func (o *orchState) expectReport(parentID, childID string) {
	o.mu.Lock()
	o.reports[report{parentID, childID}]++
	o.mu.Unlock()
}

// settleReport takes back one expectReport, unless dropReport took back all.
func (o *orchState) settleReport(parentID, childID string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	key := report{parentID, childID}
	if o.reports[key]--; o.reports[key] <= 0 {
		delete(o.reports, key)
	}
}

// pendingReports is how many reports are on their way to the Session, and
// neither read nor in its queue.
func (o *orchState) pendingReports(id string) int {
	o.mu.Lock()
	defer o.mu.Unlock()
	n := 0
	for key, count := range o.reports {
		if key.parent == id {
			n += count
		}
	}
	for key, held := range o.held {
		if key.parent == id && held.message == "" && o.reports[key] == 0 {
			n++
		}
	}
	return n
}

// deliverNotify sends a completed notify child's result to its parent. The
// child is marked notified once a Run began with the report or took it from the
// queue, so derived recovery sends one again that the parent never read.
func (h *Harness) deliverNotify(childID, parentID string, status core.RunStatus, replyText string) {
	if parentID == "" || h.isDraining() {
		return
	}
	h.orch.beginDelivery(parentID, childID)
	defer h.orch.endDelivery(parentID, childID)
	// [CONCURRENCY] the watch of the Run and a reconciliation both find it ended, so the second waits and sees what the first stored.
	defer h.orch.reporting.lock(childID)()
	key := report{parentID, childID}
	if h.orch.reportWaits(key) {
		return
	}
	child := h.reporterFacts(childID)
	if child.notified || h.orch.detachedFrom(parentID, childID, child) || !h.mayReport(parentID, child) {
		h.orch.releaseReport(key)
		return
	}
	// [CONCURRENCY] held only now, so a detached helper is not counted again while its Run's end is looked at.
	h.orch.holdReport(key, status, replyText)
	body := trimCallbackBody(replyText)
	if status == core.RunStatusCompleted && child.spawnOutput == contract.SpawnOutputNone {
		body = "completed"
	}
	message, _, err := h.deliverToSession(h.ctx, parentID, host.MessageKindSteer, contract.FormatSpawnCallback(childID, contract.SpawnStatus(status), body))
	h.reportSent(key, models.MessageID(message), err)
}

// mayReport says whether a report may reach the parent now: not after a person
// stopped it, and the reports of a schedule only as often as the cap on
// autonomous activity lets them. Those of a spawn were counted as it started.
func (h *Harness) mayReport(parentID string, child facts) bool {
	// [CONTRACT] a parent that cannot be read may have been stopped by a person, and is not woken: the report is not marked, so it is sent again.
	if stopped, err := h.isHumanStopped(h.ctx, parentID); stopped || err != nil && !isNotFound(err) {
		return false
	}
	scheduled := child.spawnMode == contract.SpawnModeNotify && child.spawnCall == ""
	return !scheduled || h.orch.takeAutoActivity(parentID)
}

// reportSent settles a report whose delivery answered with the message that
// carries it, or none when it started a Run, or with an error.
func (h *Harness) reportSent(key report, message models.MessageID, err error) {
	fate := messageDropped
	switch {
	case err == nil && message != "":
		fate = h.orch.reportQueued(key, message)
	case err == nil || isNotFound(err):
		fate = messageRead
	}
	switch {
	case fate == messageWaits:
		return
	case fate == messageRead:
		h.markNotified(key.child)
	case h.isRunning(key.parent):
		// A full queue took no more, or dropped it: the end of the parent's Run sends it again.
		return
	}
	h.orch.releaseReport(key)
}

// reporterFacts are the facts of a helper that is about to report, as stored.
// They are those cached when its Record cannot be read, and none when it is
// gone: its parent still waits to hear that it ended.
func (h *Harness) reporterFacts(childID string) facts {
	// [CONTRACT] cached first, so markNotified has facts to mark should its write to the store fail.
	known, err := h.facts(h.ctx, childID)
	if err != nil {
		return facts{}
	}
	doc, err := h.runner.Record(h.ctx, childID)
	if err != nil {
		return known
	}
	return h.sessions.view(childID, h.factsOfDoc(doc))
}

func (h *Harness) markNotified(childID string) {
	_ = h.runner.SetMetadata(context.WithoutCancel(h.ctx), childID, map[string]string{contract.SessionNotified: "true"})
	h.sessions.update(childID, func(f *facts) { f.notified = true })
}

// deliverToSession enqueues text into a live Run via QueueOnly, or starts a
// fresh Run via Harness.startRunHandle when the target is idle. It returns the
// queued message ID when enqueued into an active Run, or the fresh Run it started.
func (h *Harness) deliverToSession(ctx context.Context, targetID string, kind host.MessageKind, text string) (string, *launchHandle, error) {
	res, err := h.runner.Send(ctx, host.MessageRequest{
		SessionID: targetID,
		Kind:      kind,
		Text:      text,
		QueueOnly: true,
	})
	if err == nil {
		return res.MessageID, nil, nil
	}
	if !errors.Is(err, host.ErrNoRun) {
		return "", nil, err
	}
	started, err := h.startRunHandle(ctx, targetID, contract.Prompt{Text: text}, nil)
	if err == nil {
		h.orch.wake(targetID)
		return "", started, nil
	}
	// [CONCURRENCY] If a concurrent caller started a Run while waking an idle target, queue into that live Run.
	if errors.Is(err, host.ErrBusy) {
		res, retryErr := h.runner.Send(ctx, host.MessageRequest{
			SessionID: targetID,
			Kind:      kind,
			Text:      text,
			QueueOnly: true,
		})
		if retryErr == nil {
			return res.MessageID, nil, nil
		}
	}
	return "", nil, err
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
	meta := info.Metadata
	if meta[contract.SessionSpawnMode] != contract.SpawnModeNotify || meta[contract.SessionNotified] == "true" {
		return
	}
	parent := meta[contract.SessionParent]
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
	h.deliverNotify(info.ID, parent, info.LastRun.Status, body)
}

func trimCallbackBody(text string) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return "(no output)"
	}
	if len(text) <= maxCallbackBytes {
		return text
	}
	return text[:maxCallbackBytes] + "\n...[truncated; inspect child session for full transcript]"
}
