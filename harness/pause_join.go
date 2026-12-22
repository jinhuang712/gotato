package harness

import (
	"context"
	"errors"
	"maps"
	"slices"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

// This file holds a Run that starts under a pause which is in force already, in
// this Daemon or in another of the desk.

// holdPreparer pauses a Run that starts under a pause in force, before its
// first model call: that of a helper spawned or woken meanwhile, and one that
// follows a held Run with the messages it left.
// [CONTRACT] it is no core.AdvisoryExtension: a Run that cannot be held fails its Turn before the Turn's request is sent. A compaction can call the model first, since the runtime puts its AutoCompactor ahead of the Extensions of a profile.
type holdPreparer struct{ h *Harness }

var _ core.TurnPreparer = holdPreparer{}

// PrepareTurn implements core.TurnPreparer.
func (p holdPreparer) PrepareTurn(ctx context.Context, pending core.PendingTurn) (core.TurnPrepared, error) {
	id, run := string(pending.SessionID), pending.RunID
	if here := p.h.pauses.begin(id, run); !here && !p.h.anyPausedElsewhere() {
		return core.TurnPrepared{}, nil
	}
	line, err := p.h.lineage(ctx, id)
	if err != nil {
		return core.TurnPrepared{}, err
	}
	for _, name := range p.h.pauses.over(line) {
		if err := p.h.joinPause(ctx, name, line, run); err != nil {
			return core.TurnPrepared{}, err
		}
	}
	// [LIMITATION] by the last look, so a helper that starts within lookEvery of the pause can have one Turn before it waits.
	for _, root := range p.h.pausedElsewhere(line[1:]) {
		if err := p.h.joinDesk(ctx, root, id, run); err != nil {
			return core.TurnPrepared{}, err
		}
	}
	return core.TurnPrepared{}, nil
}

// joinPause holds run, of the first Session of line, under the pause name while
// that holds a Session of line.
func (h *Harness) joinPause(ctx context.Context, name string, line []string, run models.RunID) error {
	defer h.pauses.changing.lock(name)()
	// [CONCURRENCY] the pause may have been lifted before this had its turn, and would then never be again.
	if !slices.Contains(h.pauses.over(line), name) {
		return nil
	}
	return h.holdRun(ctx, name, line[0], run)
}

// joinDesk holds run, of the helper id, under a person's pause of root while
// another Daemon that runs root says it is in force. The pause is then in force
// here too, so its resume, and the end of root, reach this Daemon as any other.
func (h *Harness) joinDesk(ctx context.Context, root, id string, run models.RunID) error {
	name := personHold(root)
	defer h.pauses.changing.lock(name)()
	// [CONCURRENCY] asked fresh under changing: a resume before the answer shows in it, a transient failure never confirms a stale cache, and a resume after waits for its turn.
	paused, err := h.confirmPeerPaused(ctx, root)
	if err != nil || !paused {
		return err
	}
	if _, err := h.openHold(name, root, ""); err != nil {
		return err
	}
	err = h.holdRun(ctx, name, id, run)
	if _, held := h.pauses.runsOf(name); !held {
		h.pauses.remove(name)
	}
	return err
}

// confirmPeerPaused asks the Daemon that last advertised root as paused
// directly, so a transient failure never confirms a stale cached pause.
func (h *Harness) confirmPeerPaused(ctx context.Context, root string) (bool, error) {
	peer := h.runElsewhere(root)
	if peer.socket == "" || !peer.byPerson {
		return false, nil
	}
	status, err := statusOf(ctx, peer.socket)
	if err != nil {
		if isGone(err) {
			return false, nil
		}
		return false, err
	}
	if status.DataDir == h.cfg.DataDir && slices.Contains(status.Paused, root) {
		return true, nil
	}
	h.clearPeerPaused(root, peer.socket)
	return false, nil
}

func (h *Harness) clearPeerPaused(root, socket string) {
	h.peers.mu.Lock()
	defer h.peers.mu.Unlock()
	if run, ok := h.peers.at[root]; ok && run.socket == socket && run.byPerson {
		// [CONCURRENCY] peers.at is read outside mu by look, so replace it copy-on-write.
		next := maps.Clone(h.peers.at)
		run.byPerson = false
		next[root] = run
		h.peers.at = next
	}
}

// holdRun holds run, of the Session id, under the pause name, which is in force,
// unless it was detached meanwhile or its work is over. The caller holds changing.
func (h *Harness) holdRun(ctx context.Context, name, id string, run models.RunID) error {
	h.addHeld(name, id)
	if runs, _ := h.pauses.runsOf(name); runs[id] == "" {
		return nil
	}
	defer h.pausesChanged()
	_, err := h.runner.PauseSession(ctx, id, run, name)
	switch {
	case !errors.Is(err, host.ErrNoRun):
		return err
	case h.isDraining():
		// [CONTRACT] a closed Runner says the same of a Run that still goes, which would call the model past the pause.
		return host.ErrDraining
	}
	return nil
}

// pausedElsewhere lists those of ids that a person paused with their helpers in
// another Daemon, by the last look.
func (h *Harness) pausedElsewhere(ids []string) []string {
	h.peers.mu.Lock()
	defer h.peers.mu.Unlock()
	var paused []string
	for _, id := range ids {
		if h.peers.at[id].byPerson {
			paused = append(paused, id)
		}
	}
	return paused
}

// anyPausedElsewhere reports whether pausedElsewhere lists any Session at all.
func (h *Harness) anyPausedElsewhere() bool {
	h.peers.mu.Lock()
	defer h.peers.mu.Unlock()
	for _, run := range h.peers.at {
		if run.byPerson {
			return true
		}
	}
	return false
}
