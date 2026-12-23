package harness

import (
	"cmp"
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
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
	// waits holds the sends whose caller waits for the reply.
	waits *sendWaits
	sched *scheduler
	wg    sync.WaitGroup
}

func newOrchState() orchState {
	return orchState{waits: newSendWaits()}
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
	if o.sched != nil {
		// A schedule may wait for the slot.
		o.sched.poke()
	}
}

func (o *orchState) activeSpawnSlots() int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.activeSpawns
}

// admitSpawn takes a slot for a Session that callerID spawns in mode, or says
// which limit refuses it.
func (h *Harness) admitSpawn(callerID, mode string) (refusal string) {
	if !h.orch.acquireSpawnSlot() {
		return fmt.Sprintf("Maximum concurrent spawned sessions (%d) reached; wait for existing work to finish.", maxConcurrentSpawns)
	}
	// [LIVENESS] a Session that each report wakes to start the next helper would never rest.
	if mode == contract.SpawnModeNotify && !h.sessions.mayExpectReport(callerID) {
		h.orch.releaseSpawnSlot()
		return fmt.Sprintf("Nothing was started: this session reached the autonomous activity limit (%d) without human input. Do the work in this run, or end it and wait for the user.", maxAutoActivity)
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
