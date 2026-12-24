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
	defer h.reports.turns.Lock(childID)()
	// [DATA-LOSS] deleting the parent holds this lock from listing its helpers to deleting them, so none leaves in between and is deleted all the same.
	defer h.sessionLife.Lock(parentID)()
	if err := h.checkDetach(ctx, parentID, childID); err != nil {
		return err
	}
	// [CONCURRENCY] a person can pause the parent at any moment: the pause has the helper already, and the detach is refused, or passes it by until all here know it as detached.
	if err := h.pauses.beginDetach(childID); err != nil {
		return err
	}
	defer h.pauses.endDetach(childID)
	if err := h.change(childID, map[string]string{contract.SessionSpawnMode: contract.SpawnModeDetach}); err != nil {
		return err
	}
	h.reports.drop(childID)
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
	helper := readMetadata(child.Metadata)
	// [SECURITY] the group tells the parent from another Session that took its ID since.
	if !helper.isHelperOf(parentID) || !sameCollabGroup(readMetadata(parent.Metadata).collabGroup, helper.collabGroup) {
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
	if h.waits.awaitsSpawn(childID) {
		// [CONTRACT] stopping the Run of the waiting call stops this one, which a detached Session outlives.
		return models.ErrorOf(models.CodeBusy, fmt.Sprintf("harness: the spawn call that started session %s still waits for it; detach it once the call returned", childID))
	}
	events, err := h.runner.Events(ctx, childID)
	if err != nil {
		return fmt.Errorf("harness: read session %s: %w", childID, err)
	}
	if readsParent(events) {
		// [DATA-LOSS] with the parent deleted, read_segment and read_result would answer that this history was removed.
		return models.ErrorOf(models.CodeInvalidState, fmt.Sprintf("harness: session %s was forked with compacted history "+
			"or large results that only session %s holds, so it cannot be detached; keep it as a helper, or spawn a new session "+
			"with context fork and mode detach, which copies them", childID, parentID))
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
