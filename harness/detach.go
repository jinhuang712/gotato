package harness

import (
	"context"
	"fmt"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// detachHelper makes the helper childID of the Session parentID a conversation
// of its own, as spawn mode detach starts one. Its Run goes on, and it keeps
// its ID, history and collaboration group, but once this returns its parent is
// not woken for it, and is stopped and deleted without it. A refusal changes
// nothing.
func (h *Harness) detachHelper(ctx context.Context, parentID, childID string) error {
	// [CONCURRENCY] a delivery holds this lock too, and takes the parent's sessionLife after it to wake it, so both take them in this order.
	defer h.orch.reporting.lock(childID)()
	// [DATA-LOSS] deleting the parent holds this lock from listing its helpers to deleting them, so none leaves in between and is deleted all the same.
	defer h.sessionLife.lock(parentID)()
	if err := h.checkDetach(ctx, parentID, childID); err != nil {
		return err
	}
	// [CONCURRENCY] a person can pause the parent at any moment: the pause has the helper already, and the detach is refused, or passes it by until all here know it as detached.
	if err := h.pauses.beginDetach(childID); err != nil {
		return err
	}
	defer h.pauses.endDetach(childID)
	if err := h.writeMetadata(childID, map[string]string{contract.SessionSpawnMode: contract.SpawnModeDetach}); err != nil {
		return err
	}
	h.mu.Lock()
	if f := h.sessions[childID]; f != nil {
		f.spawnMode = contract.SpawnModeDetach
	}
	h.mu.Unlock()
	h.orch.dropReport(parentID, childID)
	h.hub.send(contract.NoticeSessions)
	return nil
}

// checkHelper refuses a Session that is no wait or notify helper of parentID. It
// reads the stored Records, since cached facts may be out of date.
func (h *Harness) checkHelper(ctx context.Context, parentID, childID string) error {
	parent, err := h.runner.Record(ctx, parentID)
	if err != nil {
		return fmt.Errorf("harness: read session %s: %w", parentID, err)
	}
	child, err := h.runner.Record(ctx, childID)
	if err != nil {
		return fmt.Errorf("harness: read session %s: %w", childID, err)
	}
	meta := child.Metadata
	// [SECURITY] the group tells the parent from another Session that took its ID since.
	if meta[contract.SessionParent] != parentID || !isHelperMode(meta[contract.SessionSpawnMode]) ||
		!sameCollabGroup(parent.Metadata[contract.SessionCollabGroup], meta[contract.SessionCollabGroup]) {
		return models.ErrorOf(models.CodeInvalidArgument, fmt.Sprintf("harness: session %s is not a wait or notify helper of session %s", childID, parentID))
	}
	return nil
}

// checkDetach refuses to detach a Session that is no helper of parentID, or
// that cannot do without it yet.
func (h *Harness) checkDetach(ctx context.Context, parentID, childID string) error {
	if err := h.checkHelper(ctx, parentID, childID); err != nil {
		return err
	}
	if err := h.pauses.refusesDetach(childID); err != nil {
		return err
	}
	if h.orch.waits.awaitsSpawn(childID) {
		// [CONTRACT] stopping the Run of the waiting call stops this one, which a detached Session outlives.
		return models.ErrorOf(models.CodeBusy, fmt.Sprintf("harness: the spawn call that started session %s still waits for it; detach it once the call returned", childID))
	}
	events, err := h.runner.Events(ctx, childID)
	if err != nil {
		return fmt.Errorf("harness: read session %s: %w", childID, err)
	}
	if readsParent(events) {
		// [DATA-LOSS] with the parent deleted, read_segment and read_result would answer that this history was removed.
		return models.ErrorOf(models.CodeInvalidState, fmt.Sprintf("harness: session %s was forked with compacted history or large results that only session %s holds, so it cannot be detached; keep it as a helper, or spawn a new session with context fork and mode detach, which copies them", childID, parentID))
	}
	return nil
}

// readsParent reports whether events, all those of a Session, began with
// Segments or large results that another Session's Record holds, as a fork by
// reference does. What it began with counts and not what its Context holds now:
// going back brings back what a compaction closed over.
func readsParent(events []core.Event) bool {
	for _, event := range events {
		created, ok := event.(core.SessionCreated)
		if !ok {
			continue
		}
		if len(created.Segments) > 0 {
			return true
		}
		for _, message := range created.Messages {
			if result := message.ToolResult; result != nil && result.Spilled != nil && result.Spilled.SessionID != "" {
				return true
			}
		}
	}
	return false
}

// delivery is a report that pending goroutines may still deliver.
type delivery struct {
	pending    int
	suppressed bool
}

// dropReport takes back every expectReport of a helper that will not report, and
// suppresses the deliveries that are pending.
func (o *orchState) dropReport(parentID, childID string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	key := report{parentID, childID}
	delete(o.reports, key)
	if d := o.deliveries[key]; d != nil {
		d.suppressed = true
	}
}

// beginDelivery notes a goroutine that may deliver the report of childID, until
// endDelivery.
func (o *orchState) beginDelivery(parentID, childID string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	key := report{parentID, childID}
	if o.deliveries[key] == nil {
		o.deliveries[key] = &delivery{}
	}
	o.deliveries[key].pending++
}

func (o *orchState) endDelivery(parentID, childID string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	key := report{parentID, childID}
	if d := o.deliveries[key]; d.pending > 1 {
		d.pending--
		return
	}
	delete(o.deliveries, key)
}

// isDetachedFrom reports whether the helper childID, of which child is known, left
// parentID, also when it did so since the delivery of its report began and was
// deleted.
func (h *Harness) isDetachedFrom(parentID, childID string, child facts) bool {
	h.orch.mu.Lock()
	defer h.orch.mu.Unlock()
	d := h.orch.deliveries[report{parentID, childID}]
	return child.spawnMode == contract.SpawnModeDetach || d != nil && d.suppressed
}
