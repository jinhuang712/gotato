package harness

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/record"
)

const (
	// defaultMaxSpawnDepth bounds automatic nested spawns to prevent runaway recursion.
	defaultMaxSpawnDepth = 1
	// maxConcurrentSpawns bounds active spawned Runs in one Harness (fail-fast).
	maxConcurrentSpawns = 16
	// maxAutoActivity caps consecutive autonomous wakeups/peer deliveries without human input.
	maxAutoActivity = 12
	// spawnCancelTimeout bounds detached child abort requests after parent cancellation.
	spawnCancelTimeout = 3 * time.Second
	// maxCallbackBytes trims oversized background notify replies delivered into the caller.
	maxCallbackBytes = 16 << 10
)

// orchState holds Harness-owned multi-agent orchestration state.
type orchState struct {
	mu           sync.Mutex
	activeSpawns int
	autoActivity map[string]int
	humanStopped map[string]bool
	// reports counts what still has a report on its way: the watch of a
	// background helper's Run, and a delivery.
	reports map[report]int
	// deliveries are the reports that may still be delivered. Each says whether
	// the helper was detached since, which is known here also once the helper is
	// deleted and its facts with it.
	deliveries map[report]*delivery
	// reporting lets one delivery or detach of a helper go at a time.
	reporting keyedLocker
	// waits holds the sends whose caller waits for the reply.
	waits *sendWaits
	sched *scheduler
	wg    sync.WaitGroup
}

// report names a background helper's report by who gets it and who writes it.
type report struct{ parent, child string }

func newOrchState() orchState {
	return orchState{
		autoActivity: map[string]int{},
		humanStopped: map[string]bool{},
		reports:      map[report]int{},
		deliveries:   map[report]*delivery{},
		waits:        newSendWaits(),
	}
}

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

// pendingReports is how many reports are on their way to the Session.
func (o *orchState) pendingReports(id string) int {
	o.mu.Lock()
	defer o.mu.Unlock()
	n := 0
	for key, count := range o.reports {
		if key.parent == id {
			n += count
		}
	}
	return n
}

func (o *orchState) acquireSpawnSlot() bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.activeSpawns >= maxConcurrentSpawns {
		return false
	}
	o.activeSpawns++
	return true
}

func (o *orchState) releaseSpawnSlot() {
	o.mu.Lock()
	if o.activeSpawns > 0 {
		o.activeSpawns--
	}
	o.mu.Unlock()
}

func (o *orchState) activeSpawnSlots() int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.activeSpawns
}

func (o *orchState) takeAutoActivity(sessionID string) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.autoActivity[sessionID] >= maxAutoActivity {
		return false
	}
	o.autoActivity[sessionID]++
	return true
}

func (o *orchState) resetAutoActivity(sessionID string) {
	o.mu.Lock()
	delete(o.autoActivity, sessionID)
	o.mu.Unlock()
}

func (o *orchState) markHumanStopped(id string) {
	o.mu.Lock()
	o.humanStopped[id] = true
	o.mu.Unlock()
}

func (o *orchState) clearHumanStopped(id string) bool {
	o.mu.Lock()
	was := o.humanStopped[id]
	delete(o.humanStopped, id)
	o.mu.Unlock()
	return was
}

func (o *orchState) isHumanStoppedMem(id string) bool {
	o.mu.Lock()
	stopped := o.humanStopped[id]
	o.mu.Unlock()
	return stopped
}

func (o *orchState) forget(id string) {
	o.mu.Lock()
	delete(o.autoActivity, id)
	delete(o.humanStopped, id)
	o.mu.Unlock()
	o.waits.abandon(id, "that session was deleted")
}

func (h *Harness) isHumanStopped(ctx context.Context, id string) bool {
	if h.orch.isHumanStoppedMem(id) {
		return true
	}
	f, err := h.facts(ctx, id)
	return err == nil && f.humanStopped
}

// abortSession wraps RuntimeRouteAbort to record explicit human Stop authority.
func (h *Harness) abortSession(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id != "" && (h.isRunning(id) || h.isAdmitted(id)) {
		// [CONTRACT] Record human stop before aborting so RunEnded reconciliation cannot auto-wake the Session.
		h.orch.markHumanStopped(id)
		// [LIVENESS] The Run that would reply ends here, so its askers do not sit out the timeout.
		h.orch.waits.abandon(id, "that session was stopped by the user")
		h.mu.Lock()
		if f := h.sessions[id]; f != nil {
			f.humanStopped = true
		}
		h.mu.Unlock()
		_ = h.runner.SetMetadata(r.Context(), id, map[string]string{contract.SessionHumanStopped: "true"})
	}
	h.recovering(h.api).ServeHTTP(w, r)
}

// clearHumanTurnState resets autonomous-activity budgets, human_stopped marks,
// and detached spawn depth whenever a human directly drives a Session.
func (h *Harness) clearHumanTurnState(ctx context.Context, id string) {
	h.orch.resetAutoActivity(id)
	f, err := h.facts(ctx, id)
	wasStopped := h.orch.clearHumanStopped(id) || h.resetCachedHumanTurn(id)
	if err != nil {
		return
	}
	f.humanStopped = f.humanStopped || wasStopped
	update := humanTurnMetadataReset(f)
	if len(update) > 0 {
		// [DATA-LOSS] Clear persisted stop and depth marks so restarts respect human resumption.
		_ = h.runner.SetMetadata(ctx, id, update)
	}
}

func (h *Harness) resetCachedHumanTurn(id string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	cached := h.sessions[id]
	if cached == nil {
		return false
	}
	wasStopped := cached.humanStopped
	cached.humanStopped = false
	if cached.spawnMode == contract.SpawnModeDetach && cached.spawnDepth > 0 {
		cached.spawnDepth = 0
	}
	return wasStopped
}

func humanTurnMetadataReset(f facts) map[string]string {
	update := map[string]string{}
	if f.humanStopped {
		update[contract.SessionHumanStopped] = ""
	}
	if f.spawnMode == contract.SpawnModeDetach && f.spawnDepth > 0 {
		update[contract.SessionSpawnDepth] = ""
	}
	return update
}

// ensureCollabGroup returns the caller's immutable collaboration group ID,
// lazily initializing it from the root Record's epoch on first spawn.
func (h *Harness) ensureCollabGroup(ctx context.Context, callerID string) (string, facts, error) {
	f, err := h.facts(ctx, callerID)
	if err != nil {
		return "", facts{}, err
	}
	if f.collabGroup != "" {
		return f.collabGroup, f, nil
	}
	doc, err := h.runner.Record(ctx, callerID)
	if err != nil {
		return "", facts{}, err
	}
	group := orDefault(doc.RecordEpoch, callerID)
	if err := h.runner.SetMetadata(ctx, callerID, map[string]string{contract.SessionCollabGroup: group}); err != nil {
		return "", facts{}, err
	}
	h.mu.Lock()
	if cached := h.sessions[callerID]; cached != nil {
		cached.collabGroup = group
	}
	h.mu.Unlock()
	f.collabGroup = group
	return group, f, nil
}

// deleteSession intercepts DELETE RuntimeRouteSession so dependent wait/notify
// helpers and schedules owned by id are aborted and removed before id itself,
// while independent detach peers stay untouched. Detached schedules of id stay
// too, with the MCP servers that are off for id now. An id that another live
// Instance writes is refused with nothing of it changed; one that starts a Run of
// id after that look has the runtime refuse the delete with its helpers gone.
func (h *Harness) deleteSession(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	// [OWNERSHIP] asked again here, since a forwarded request skips the look of whereItRuns and another Instance may have claimed id while this one waited for its turn.
	writer, held, err := h.activeWriterStatus(r.Context(), id, nil)
	switch {
	case held:
		writeNotWriter(w, writer.address)
		return
	case err != nil && !isNotFound(err):
		// [DATA-LOSS] who writes id is unknown, and what goes with it cannot be brought back.
		writeError(w, writerUnknown(r.Context(), err))
		return
	}
	if h.orch.sched != nil {
		h.orch.sched.cancelForParent(id)
		// [DATA-LOSS] kept before id is deleted, from the store since another Daemon may have switched a server; a Session that cannot be read leaves its schedules the servers they have.
		if f, err := h.factsForMutation(r.Context(), id); err == nil {
			h.orch.sched.keepMCPOff(id, f.mcpOff)
		}
	}
	h.deleteDependentHelpers(r.Context(), id)
	h.recovering(h.api).ServeHTTP(w, r)
}

// writerUnknown is the answer to a request that changed nothing, since err kept
// the store from telling who writes its Session: a store_failure that says it was
// not run, as the runtime answers it. An err of another code, or of a caller that
// is gone, is returned as it is.
func writerUnknown(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return err
	}
	if typed, ok := errors.AsType[*models.RuntimeError](err); ok {
		if typed.Code != models.CodeStoreFailure || typed.NotRun {
			return err
		}
		// [CONTRACT] a store does not know what its failure kept from running, so a copy says it: the error is the store's, which may return it to others.
		marked := *typed
		marked.NotRun = true
		return &marked
	}
	failure := models.ErrorOf(models.CodeStoreFailure, "harness: the store does not tell who writes the session")
	failure.Cause, failure.NotRun = err, true
	return failure
}

func (h *Harness) deleteDependentHelpers(ctx context.Context, parentID string) {
	for _, child := range h.listHelpersOf(ctx, parentID) {
		if h.orch.sched != nil {
			h.orch.sched.cancelForParent(child)
		}
		_ = h.runner.AbortSession(ctx, child)
		h.waitEnded(ctx, child)
		// [DATA-LOSS] Remove by-reference helpers before parent deletion so no dangling spill/segment refs remain.
		_ = h.runner.DeleteSession(ctx, child)
	}
}

func (h *Harness) waitEnded(ctx context.Context, id string) {
	h.mu.Lock()
	ended := h.ended[id]
	h.mu.Unlock()
	if ended == nil {
		return
	}
	select {
	case <-ended:
	case <-ctx.Done():
	}
}

func (h *Harness) listHelpersOf(ctx context.Context, parentID string) []string {
	var helpers []string
	h.forEachSession(ctx, func(info record.Info) {
		if info.Metadata[contract.SessionParent] == parentID && isHelperMode(info.Metadata[contract.SessionSpawnMode]) {
			helpers = append(helpers, info.ID)
		}
	})
	return helpers
}

func isHelperMode(mode string) bool {
	return mode == contract.SpawnModeWait || mode == contract.SpawnModeNotify
}

// deliverNotify delivers a completed notify child's result to its parent and
// marks the child notified so derived recovery never redelivers it.
func (h *Harness) deliverNotify(childID, parentID string, status core.RunStatus, replyText string) {
	if parentID == "" || h.isDraining() {
		return
	}
	h.orch.beginDelivery(parentID, childID)
	defer h.orch.endDelivery(parentID, childID)
	// [CONCURRENCY] the watch of the Run and a reconciliation both find it ended, so the second waits and sees what the first stored.
	defer h.orch.reporting.lock(childID)()
	child := h.reporterFacts(childID)
	if child.notified || h.isDetachedFrom(parentID, childID, child) {
		return
	}
	// [CONCURRENCY] counted only now, so a detached helper is not counted again while its Run's end is looked at.
	h.orch.expectReport(parentID, childID)
	defer h.orch.settleReport(parentID, childID)
	if h.isHumanStopped(h.ctx, parentID) || !h.orch.takeAutoActivity(parentID) {
		return
	}
	body := trimCallbackBody(replyText)
	if status == core.RunStatusCompleted && child.spawnOutput == contract.SpawnOutputNone {
		body = "completed"
	}
	framed := contract.FormatSpawnCallback(childID, string(status), body)
	if _, _, err := h.deliverToSession(h.ctx, parentID, host.MessageKindSteer, framed); err != nil {
		if isNotFound(err) {
			h.markNotified(childID)
		}
		return
	}
	h.markNotified(childID)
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
	return h.viewFacts(childID, factsOfDoc(doc))
}

func (h *Harness) markNotified(childID string) {
	_ = h.runner.SetMetadata(context.WithoutCancel(h.ctx), childID, map[string]string{contract.SessionNotified: "true"})
	h.mu.Lock()
	if f := h.sessions[childID]; f != nil {
		f.notified = true
	}
	h.mu.Unlock()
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
	h.forEachSession(h.ctx, func(info record.Info) {
		h.maybeReconcileNotify(info, parentID)
	})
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
