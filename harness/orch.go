package harness

import (
	"cmp"
	"context"
	"fmt"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
)

const (
	// defaultMaxSpawnDepth bounds automatic nested spawns to prevent runaway recursion.
	defaultMaxSpawnDepth = 1
	// maxAutoActivity caps consecutive autonomous wakeups/peer deliveries without human input.
	maxAutoActivity = 12
	// spawnCancelTimeout bounds detached child abort requests after parent cancellation.
	spawnCancelTimeout = 3 * time.Second
	// maxCallbackBytes trims oversized background notify replies delivered into the caller.
	maxCallbackBytes = 16 << 10
)

// admitSpawn takes a slot for a Session that callerID spawns in mode, or says
// which limit refuses it.
func (h *Harness) admitSpawn(callerID, mode string) (refusal string) {
	if !h.slots.take() {
		return fmt.Sprintf("Maximum concurrent spawned sessions (%d) reached; wait for existing work to finish.", maxConcurrentSpawns)
	}
	// [LIVENESS] a Session that each report wakes to start the next helper would never rest.
	if mode == contract.SpawnModeNotify && !h.sessions.mayExpectReport(callerID) {
		h.releaseSlot()
		return fmt.Sprintf("Nothing was started: this session reached the autonomous activity limit (%d) without human input. "+
			"Do the work in this run, or end it and wait for the user.", maxAutoActivity)
	}
	return ""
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
	if f.epoch == "" {
		if f, err = h.readFacts(ctx, callerID); err != nil {
			return "", facts{}, err
		}
	}
	group := cmp.Or(f.epoch, callerID)
	if err := h.change(callerID, map[string]string{contract.SessionCollabGroup: group}); err != nil {
		return "", facts{}, err
	}
	f.collabGroup = group
	return group, f, nil
}

func isHelperMode(mode string) bool {
	return mode == contract.SpawnModeWait || mode == contract.SpawnModeNotify
}
