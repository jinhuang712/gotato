package harness

import (
	"context"
	"fmt"
	"maps"
	"slices"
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
	autoActivity map[string]int
	humanStopped map[string]bool
	// reports counts what still has a report on its way: the watch of a
	// background helper's Run, and a delivery.
	reports map[report]int
	// deliveries are the reports that may still be delivered. Each says whether
	// the helper was detached since, which is known here also once the helper is
	// deleted and its facts with it.
	deliveries map[report]*delivery
	// held are the reports sent to a parent that has not read them yet.
	held map[report]*heldReport
	// woken says no person wrote to a Session since a report or a peer started
	// a Run of it.
	woken map[string]bool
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
		held:         map[report]*heldReport{},
		woken:        map[string]bool{},
		waits:        newSendWaits(),
	}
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

func (o *orchState) takeAutoActivity(sessionID string) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.autoActivity[sessionID] >= maxAutoActivity {
		return false
	}
	o.autoActivity[sessionID]++
	return true
}

// wake notes that a report or a peer started a Run of the Session.
func (o *orchState) wake(sessionID string) {
	o.mu.Lock()
	o.woken[sessionID] = true
	o.mu.Unlock()
}

// admitSpawn takes a slot for a Session that callerID spawns in mode, or says
// which limit refuses it.
func (o *orchState) admitSpawn(callerID, mode string) (refusal string) {
	if !o.acquireSpawnSlot() {
		return fmt.Sprintf("Maximum concurrent spawned sessions (%d) reached; wait for existing work to finish.", maxConcurrentSpawns)
	}
	// [LIVENESS] a Session that each report wakes to start the next helper would never rest.
	if mode == contract.SpawnModeNotify && !o.mayExpectReport(callerID) {
		o.releaseSpawnSlot()
		return fmt.Sprintf("Nothing was started: this session reached the autonomous activity limit (%d) without human input. Do the work in this run, or end it and wait for the user.", maxAutoActivity)
	}
	return ""
}

// mayExpectReport reports whether the Session may start one more background
// helper. The report of one started without a person wakes the Session again,
// so it counts as autonomous activity, and none is started past the cap.
func (o *orchState) mayExpectReport(sessionID string) bool {
	o.mu.Lock()
	woken := o.woken[sessionID]
	o.mu.Unlock()
	return !woken || o.takeAutoActivity(sessionID)
}

// resetAutoActivity lets the Session, to which a person wrote, and those that
// of says go with it, act on their own again.
func (o *orchState) resetAutoActivity(sessionID string, of func(id string) bool) {
	o.mu.Lock()
	delete(o.woken, sessionID)
	delete(o.autoActivity, sessionID)
	counted := slices.Collect(maps.Keys(o.autoActivity))
	o.mu.Unlock()
	counted = slices.DeleteFunc(counted, func(id string) bool { return !of(id) })
	o.mu.Lock()
	for _, id := range counted {
		delete(o.autoActivity, id)
	}
	o.mu.Unlock()
}

func (o *orchState) forget(id string) {
	o.mu.Lock()
	delete(o.autoActivity, id)
	delete(o.humanStopped, id)
	delete(o.woken, id)
	o.forgetReports(id)
	o.mu.Unlock()
	o.waits.abandon(id, "that session was deleted")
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
	h.sessions.update(callerID, func(cached *facts) { cached.collabGroup = group })
	f.collabGroup = group
	return group, f, nil
}

func isHelperMode(mode string) bool {
	return mode == contract.SpawnModeWait || mode == contract.SpawnModeNotify
}
