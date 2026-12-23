package host

import (
	"context"
	"maps"
	"slices"
	"sync"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

// runHandle is one admission: the Run it admitted and those that follow it, one
// after the other, with the messages the one before left. It exists from
// admission until the last of them is over, so a Run still waiting on the
// Session lock is visible to AbortSession and to Drain instead of being an
// untracked inflight slot.
type runHandle struct {
	sessionID string
	// liveMu is held while a message for the Run goes to its live Session, which
	// may take as long as a store write (messages.go). The live Session changes
	// under liveMu and mu both, so no message goes to one that is withdrawn, and
	// is read under either.
	//
	// Lock order: liveMu, then mu, then the locks of the live Session that no
	// write holds (core.Session.Pause, Resume and PauseState).
	liveMu sync.Mutex
	// next holds the messages a settled Run left in its queues, for the Run that
	// follows it (guarded by liveMu).
	next []core.Queued

	// mu guards what follows, and is never held across a call that may read or
	// write the store, so a call that takes it alone answers at once.
	mu  sync.Mutex
	run handledRun
	// coming says a live Session is still to come: of the Run, or of the one that
	// follows it.
	coming bool
	// nextPause are the keys that still held the settled Run, for the Run that
	// follows it. They wait here until that Run has a live Session to take them,
	// however long it waits for the Session.
	nextPause heldKeys
	// stopNext keeps a stop that came once the Run had settled, for the Run that
	// follows it.
	stopNext bool
	// drained says the drain stopped a Run of the handle at its deadline.
	drained bool
	// changed is closed, and replaced, when the live Session is attached or
	// withdrawn and when its Run begins. Once the handle is over it stays closed.
	changed chan struct{}
}

// handledRun is the Run a handle has now. The Run that follows is a new value.
type handledRun struct {
	// id is empty until the Run has begun.
	id models.RunID
	// live is the live Session, while it takes messages.
	live *core.Session
	// cancel stops the Run while it has no live Session yet: it waits for the
	// Session or loads it.
	cancel  context.CancelFunc
	stopped bool
	// settled says the Run has ended and only its save and release remain, or a
	// Run that follows is to take its place.
	settled bool
}

func newRunHandle(sessionID string, cancel context.CancelFunc) *runHandle {
	return &runHandle{
		sessionID: sessionID,
		run:       handledRun{cancel: cancel},
		coming:    true,
		changed:   make(chan struct{}),
	}
}

// runView is how a handle stands at one moment.
type runView struct {
	// live is the live Session, nil when there is none now, and begun says that
	// its Run has started.
	live  *core.Session
	begun bool
	// coming says that a live Session is still to come.
	coming bool
	// changed closes once the handle stands otherwise, and is closed already when
	// it is over.
	changed <-chan struct{}
}

// expected reports whether a Run goes on the handle or is to come.
func (v runView) expected() bool { return v.live != nil || v.coming }

// view is how the handle stands now.
// [LIVENESS] changed is read in one step with the rest, so whoever waits on it misses no change.
func (h *runHandle) view() runView {
	h.mu.Lock()
	defer h.mu.Unlock()
	return runView{live: h.run.live, begun: h.run.id != "", coming: h.coming, changed: h.changed}
}

// changeLocked wakes whoever waits on a view. The caller holds mu.
func (h *runHandle) changeLocked() {
	close(h.changed)
	h.changed = make(chan struct{})
}

// attachLive makes the Run's live Session reachable for messages and for a stop,
// and gives it the keys that hold the Run from the one before it.
// [CONCURRENCY] the keys move under mu, so a resume finds them on the handle or in the live Session, and never in neither.
func (h *runHandle) attachLive(live *core.Session) {
	h.liveMu.Lock()
	defer h.liveMu.Unlock()
	h.mu.Lock()
	defer h.mu.Unlock()
	seedPause(live, h.nextPause)
	h.nextPause = nil
	h.run.live, h.coming = live, false
	h.changeLocked()
}

// begin records the ID of the Run as its live Session starts it.
func (h *runHandle) begin(runID models.RunID) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.run.id = runID
	h.changeLocked()
}

// detachLive withdraws the live Session once its Run has settled, and takes
// what its queues still hold, in one step under the lock a message is
// delivered under: a message is either in the Run's queue here, or it finds no
// live Session and starts a Run of its own. When the Run is to be followed by
// another (follow), the handle waits for that Run's live Session, so a
// message that arrives meanwhile queues behind the leftovers instead of
// jumping ahead of them, and a pause or a resume finds that Run. The keys that
// still hold the settled Run go on to that Run, and to no other.
//
// The notices the Run left are returned and not followed: a notice asks for
// no work, so it waits for the next Run instead of starting one.
func (h *runHandle) detachLive(follow func([]core.Queued) bool) (notices []core.Queued) {
	h.liveMu.Lock()
	defer h.liveMu.Unlock()
	live := h.run.live
	var left []core.Queued
	if live != nil {
		notices, left = splitNotices(takeQueued(live))
	}
	// The messages that are not followed are reported dropped here, which writes:
	// mu is not held yet.
	followed := len(left) > 0 && follow(left)
	h.mu.Lock()
	defer h.mu.Unlock()
	h.run.live = nil
	if followed {
		h.next, h.nextPause, h.coming = left, takePause(live), true
	}
	h.changeLocked()
	return notices
}

// follow makes the handle that of the Run that follows the settled one, which
// cancel stops. A stop that reached the settled Run is over with it, and one that
// came after is for this one.
func (h *runHandle) follow(cancel context.CancelFunc) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.run = handledRun{cancel: cancel, stopped: h.stopNext}
	h.stopNext = false
}

// takeNext returns the leftovers the settled Run handed over, once. The keys
// that held it stay for attachLive.
func (h *runHandle) takeNext() []core.Queued {
	h.liveMu.Lock()
	defer h.liveMu.Unlock()
	next := h.next
	h.next = nil
	return next
}

// paused reports whether a key holds the Run, or is to hold the one that
// follows it. The keys of a live Session whose Run has not begun are not seen:
// that Run asks again as it starts.
func (h *runHandle) paused() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.nextPause) > 0 || (h.run.live != nil && len(h.run.live.PauseState().Keys) > 0)
}

// resumeUnder releases key for a caller that names the Run runID, wherever the
// key is now: in the live Session, or here while the Run it is to hold has none
// yet. It fails as core.Session.Resume does, or with ErrNoRun, when that Run had
// no say. admit and done run under mu around the release, so the Runner can
// serialize it against Close without taking liveMu.
func (h *runHandle) resumeUnder(runID models.RunID, key string, admit func() error, done func()) (core.PauseState, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if err := admit(); err != nil {
		return core.PauseState{}, err
	}
	defer done()
	if h.run.live != nil {
		return h.run.live.Resume(runID, key)
	}
	if _, held := h.nextPause[key][runID]; !held {
		return core.PauseState{}, ErrNoRun
	}
	delete(h.nextPause, key)
	return core.PauseState{}, nil
}

// finish says the handle is over, so whoever waits for a live Session stops
// waiting. Keys that no Run came to take go with it.
func (h *runHandle) finish() {
	h.liveMu.Lock()
	defer h.liveMu.Unlock()
	h.mu.Lock()
	defer h.mu.Unlock()
	h.run.live, h.coming, h.nextPause = nil, false, nil
	close(h.changed)
}

// startedSession returns the live Session once its Run has started, waiting for
// the Run that follows a settled one too. It fails with ErrNoRun when no Run is
// left to start.
// [CONCURRENCY] a live Session is reachable a moment before its Run starts, and a pause then would find no Run to hold.
func (h *runHandle) startedSession(ctx context.Context) (*core.Session, error) {
	for {
		view := h.view()
		switch {
		case !view.expected():
			return nil, ErrNoRun
		case view.live != nil && view.begun:
			return view.live, nil
		}
		if err := awaitAny(ctx, view.changed); err != nil {
			return nil, err
		}
	}
}

// onRun calls do with the live Session once its Run has started, or fails as
// startedSession does.
func (h *runHandle) onRun(ctx context.Context, do func(*core.Session) error) error {
	for {
		live, err := h.startedSession(ctx)
		if err != nil {
			return err
		}
		if called, err := h.whileLive(live, do); called {
			return err
		}
	}
}

// whileLive calls do with live, and reports false without the call when it is
// not the Run's live Session any more.
// [CONCURRENCY] do runs under mu, so what it changes is there before the Run is detached, or it finds the Run that follows; it must not read or write the store.
func (h *runHandle) whileLive(live *core.Session, do func(*core.Session) error) (called bool, err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.run.live != live {
		return false, nil
	}
	return true, do(live)
}

// setMetadata writes through the live Session's Journal while it owns the Record.
func (h *runHandle) setMetadata(ctx context.Context, metadata map[string]string) error {
	h.liveMu.Lock()
	defer h.liveMu.Unlock()
	// [OWNERSHIP] a detached or unsaved Run leaves the write to the persistent path.
	switch {
	case h.run.live == nil:
		return models.ErrorOf(models.CodeInvalidState, "host: the run is over")
	case !h.run.live.Transcript().Capabilities().Durable:
		return models.ErrorOf(models.CodeInvalidState, "host: the run is not saved")
	}
	events := make([]core.Event, 0, len(metadata))
	for _, key := range slices.Sorted(maps.Keys(metadata)) {
		events = append(events, core.MetadataChanged{
			Header: core.NewHeader(models.SessionID(h.sessionID), "", 0), Key: key, Value: metadata[key],
		})
	}
	_, err := writeEvents(ctx, h.run.live, events)
	return err
}

// send puts the message in the live Session's queue, or fails with
// invalid_state when the Run has no live Session any more.
func (h *runHandle) send(ctx context.Context, kind MessageKind, message models.Message) error {
	h.liveMu.Lock()
	defer h.liveMu.Unlock()
	live := h.run.live
	if live == nil {
		return models.ErrorOf(models.CodeInvalidState, "host: the run is over")
	}
	switch kind {
	case MessageKindFollowUp:
		return live.FollowUp(ctx, message)
	case MessageKindInterrupt:
		return live.Interrupt(ctx, message)
	default:
		return live.Steer(ctx, message)
	}
}

// withdraw takes a waiting message back from the live Session, or fails with
// invalid_state when it does not wait there.
func (h *runHandle) withdraw(id models.MessageID) (models.Message, error) {
	h.liveMu.Lock()
	defer h.liveMu.Unlock()
	if h.run.live == nil {
		return models.Message{}, ErrNoRun
	}
	return withdraw(h.run.live, id)
}

// retargetHandle moves an admitted Run to the Session ID it turned out to own.
// A Run registers before its Session is loaded, so a newly created Session's
// generated ID has to be attached afterwards.
func (r *Runner) retargetHandle(handle *runHandle, sessionID string) {
	admitted := handle.sessionID
	handle.sessionID = sessionID
	r.runs.Move(handle, admitted, sessionID)
}

// unregisterHandle drops an admitted Run that is over.
// [LIVENESS] it leaves the table first, so a call that the end wakes does not find it again and wait for good.
func (r *Runner) unregisterHandle(handle *runHandle) {
	r.runs.Remove(handle, handle.sessionID)
	handle.finish()
}
