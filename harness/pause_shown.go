package harness

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
)

// This file says what a Client is shown of the pauses, and tells it of changes.

// The first and the longest wait between two looks at the Runs that are pausing.
const (
	pauseLookFirst = 50 * time.Millisecond
	pauseLookMax   = 2 * time.Second
)

// pauseOf is SessionInfo.Pause of a Session at work.
func (h *Harness) pauseOf(ctx context.Context, id string) string {
	if held, _ := h.pauses.holding(id); !held {
		return ""
	}
	h.mu.Lock()
	run := h.running[id]
	h.mu.Unlock()
	// [LIVENESS] the Runner would wait for a Run that is still to start, and the list with it.
	if run == "" {
		return contract.PausePausing
	}
	if state, err := h.runner.PauseState(ctx, id); err == nil && state.Waiting {
		return contract.PausePaused
	}
	return contract.PausePausing
}

// pausesChanged tells the Clients that what is paused changed, and again as the
// Runs that are pausing come to wait, which no Event says.
func (h *Harness) pausesChanged() {
	h.hub.send(contract.NoticeSessions)
	h.pauses.watch.trigger(&h.orch.wg, h.watchPausing)
}

// watchPausing sends a notice as the Sessions that are pausing change, until
// there are none.
func (h *Harness) watchPausing() {
	last := h.pausingIDs()
	// [CONCURRENCY] a Run may have come to wait since the notice of the pause.
	h.hub.send(contract.NoticeSessions)
	for wait := pauseLookFirst; len(last) > 0; wait = min(wait*2, pauseLookMax) {
		select {
		case <-h.ctx.Done():
			return
		case <-time.After(wait):
		}
		if now := h.pausingIDs(); !slices.Equal(now, last) {
			last = now
			h.hub.send(contract.NoticeSessions)
		}
	}
}

// pausingIDs lists the Sessions whose held Run does not wait yet, sorted.
func (h *Harness) pausingIDs() []string {
	h.mu.Lock()
	ids := slices.Collect(maps.Keys(h.admissions))
	h.mu.Unlock()
	slices.Sort(ids)
	return slices.DeleteFunc(ids, func(id string) bool { return h.pauseOf(h.ctx, id) != contract.PausePausing })
}
