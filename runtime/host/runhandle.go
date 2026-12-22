package host

import (
	"context"
	"maps"
	"slices"
	"sync"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

// latch is a channel that closes once, and knows that it has. It has no lock of
// its own: mu of the runHandle that holds it guards it, and a goroutine waits on
// the ch it read under mu. A latch that is to close again is replaced by a new one.
type latch struct {
	ch     chan struct{}
	closed bool
}

func newLatch() latch { return latch{ch: make(chan struct{})} }

// closeLocked wakes whoever waits on ch, and does nothing once it has.
// [CONCURRENCY] the caller holds mu, so a Run that starts and one that settles without it close begun once.
func (l *latch) closeLocked() {
	if !l.closed {
		l.closed = true
		close(l.ch)
	}
}

// runHandle is one admitted Run. It exists from admission until the Run
// settles, so a Run still waiting on the Session lock is visible to
// AbortSession and to Drain instead of being an untracked inflight slot.
type runHandle struct {
	sessionID string
	runStop
	// wait makes the Run wait for a busy Session whatever the admission
	// policy: a message that waited for the Run before it to end.
	wait bool
	// over is closed when the Run is unregistered, after it has released its
	// Session.
	over     chan struct{}
	overOnce sync.Once
	// begun is closed once the Run has started (runID), or has settled without
	// (guarded by mu).
	begun latch
	// liveMu is held while a message for the Run goes to live, its live Session
	// while it runs (see messages.go), which may take as long as a store write.
	//
	// live changes under liveMu and mu both, so no message goes to a Session that
	// is withdrawn, and is read under either. ready and liveChanged are mu's.
	// ready is closed once there is a live Session, or the Run is over.
	// liveChanged is closed, and replaced, whenever live is attached or withdrawn,
	// its Run starts, or the Run is over.
	//
	// Lock order: liveMu, then mu, then the locks of live that no write holds
	// (core.Session.Pause, Resume and PauseState).
	liveMu      sync.Mutex
	live        *core.Session
	liveChanged chan struct{}
	ready       latch
	// next holds the messages a settled Run left in its queues, for the Run that
	// follows it (guarded by liveMu).
	next []core.Queued
	// nextPause are the keys that still held that Run, for the Run that follows
	// it (guarded by mu). They wait here until that Run has a live Session to
	// take them, however long it waits for the Session.
	nextPause heldKeys
}

func newRunHandle(sessionID string, cancel context.CancelFunc, wait bool) *runHandle {
	h := &runHandle{
		sessionID: sessionID,
		ready:     newLatch(),
		begun:     newLatch(),
		wait:      wait,
		over:      make(chan struct{}),
	}
	h.cancel = cancel
	return h
}

// attachRunID records the RunID the Session assigned. The first one wins.
func (h *runHandle) attachRunID(runID models.RunID) {
	h.mu.Lock()
	if h.runID == "" {
		h.runID = runID
		h.begun.closeLocked()
		h.signalLiveLocked()
	}
	h.mu.Unlock()
}

// attachLive makes the Run's live Session reachable for messages, and gives it
// the keys that hold the Run from the one before it.
// [CONCURRENCY] the keys move under mu, so a resume finds them on the handle or in the live Session, and never in neither.
func (h *runHandle) attachLive(live *core.Session) {
	h.liveMu.Lock()
	defer h.liveMu.Unlock()
	h.mu.Lock()
	defer h.mu.Unlock()
	seedPause(live, h.nextPause)
	h.nextPause = nil
	h.live = live
	h.ready.closeLocked()
	h.signalLiveLocked()
}

// signalLiveLocked wakes whoever waits for a change of the live Session. The
// caller holds mu.
func (h *runHandle) signalLiveLocked() {
	if h.liveChanged != nil {
		close(h.liveChanged)
		h.liveChanged = nil
	}
}

// liveChangedLocked returns the channel that closes at the next change of the
// live Session. The caller holds mu.
func (h *runHandle) liveChangedLocked() <-chan struct{} {
	if h.liveChanged == nil {
		h.liveChanged = make(chan struct{})
	}
	return h.liveChanged
}

// nextLiveChange is liveChangedLocked for a caller that does not hold mu.
func (h *runHandle) nextLiveChange() <-chan struct{} {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.liveChangedLocked()
}

// awaitChange blocks until changed closes, the Run is over, or ctx ends.
func (h *runHandle) awaitChange(ctx context.Context, changed <-chan struct{}) error {
	select {
	case <-changed:
		return nil
	case <-h.over:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// nextLiveChan returns the channel that closes once the Run, or the one that
// follows it, has a live Session. It is closed when there is one, and nil when
// none is to come, so nobody goes round and round for it.
func (h *runHandle) nextLiveChan() <-chan struct{} {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.live == nil && h.ready.closed {
		return nil
	}
	return h.ready.ch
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
	live := h.live
	var left []core.Queued
	if live != nil {
		notices, left = splitNotices(takeQueued(live))
	}
	// The messages that are not followed are reported dropped here, which writes:
	// mu is not held yet.
	followed := len(left) > 0 && follow(left)
	h.mu.Lock()
	defer h.mu.Unlock()
	h.live = nil
	if followed {
		h.next, h.nextPause = left, takePause(live)
		h.ready = newLatch()
	} else {
		h.ready.closeLocked()
	}
	h.begun.closeLocked()
	h.signalLiveLocked()
	return notices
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
	return len(h.nextPause) > 0 || (h.live != nil && len(h.live.PauseState().Keys) > 0)
}

// resume releases key for a caller that names the Run runID, wherever the key is
// now: in the live Session, or here while the Run it is to hold has none yet.
// It fails as core.Session.Resume does, or with ErrNoRun, when that Run had no
// say.
func (h *runHandle) resume(runID models.RunID, key string) (core.PauseState, error) {
	return h.resumeUnder(runID, key, nil, nil)
}

// resumeUnder is resume with an optional admit/done pair run under mu around the
// release, so the Runner can serialize it against Close without taking liveMu.
func (h *runHandle) resumeUnder(runID models.RunID, key string, admit func() error, done func()) (core.PauseState, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if admit != nil {
		if err := admit(); err != nil {
			return core.PauseState{}, err
		}
		defer done()
	}
	if h.live != nil {
		return h.live.Resume(runID, key)
	}
	if _, held := h.nextPause[key][runID]; !held {
		return core.PauseState{}, ErrNoRun
	}
	delete(h.nextPause, key)
	return core.PauseState{}, nil
}

// finish says the Run is over, so a message that waited for its live Session
// stops waiting. Keys that no Run came to take go with it.
func (h *runHandle) finish() {
	h.liveMu.Lock()
	defer h.liveMu.Unlock()
	h.mu.Lock()
	defer h.mu.Unlock()
	h.nextPause = nil
	h.ready.closeLocked()
	h.signalLiveLocked()
}

// hasLive reports whether the Run has a live Session now.
func (h *runHandle) hasLive() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.live != nil
}

// startedSession returns the live Session once its Run has started, waiting for
// the Run that follows a settled one too. It fails with ErrNoRun when no Run is
// left to start.
func (h *runHandle) startedSession(ctx context.Context) (*core.Session, error) {
	for {
		live, wait := h.started()
		if wait == nil {
			if live == nil {
				return nil, ErrNoRun
			}
			return live, nil
		}
		select {
		case <-wait:
		case <-h.over:
			return nil, ErrNoRun
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// started returns the live Session whose Run has started, or the channel that
// closes once there may be one: neither when no Run is left to start.
// [CONCURRENCY] a live Session is reachable a moment before its Run starts, and a pause then would find no Run to hold.
func (h *runHandle) started() (live *core.Session, wait <-chan struct{}) {
	h.mu.Lock()
	defer h.mu.Unlock()
	switch {
	case h.live != nil && h.runID != "":
		return h.live, nil
	case h.live != nil:
		return nil, h.begun.ch
	case h.ready.closed:
		return nil, nil
	}
	return nil, h.ready.ch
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
	if h.live != live {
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
	case h.live == nil:
		return models.ErrorOf(models.CodeInvalidState, "host: the run is over")
	case !h.live.Transcript().Capabilities().Durable:
		return models.ErrorOf(models.CodeInvalidState, "host: the run is not saved")
	}
	events := make([]core.Event, 0, len(metadata))
	for _, key := range slices.Sorted(maps.Keys(metadata)) {
		events = append(events, core.MetadataChanged{
			Header: core.NewHeader(models.SessionID(h.sessionID), "", 0), Key: key, Value: metadata[key],
		})
	}
	_, err := writeEvents(ctx, h.live, events)
	return err
}

// send puts the message in the live Session's queue, or fails with
// invalid_state when the Run has no live Session any more.
func (h *runHandle) send(ctx context.Context, kind MessageKind, message models.Message) error {
	h.liveMu.Lock()
	defer h.liveMu.Unlock()
	live := h.live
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
	if h.live == nil {
		return models.Message{}, ErrNoRun
	}
	return withdraw(h.live, id)
}

// retargetHandle moves an admitted Run to the Session ID it turned out to own.
// A Run registers before its Session is loaded, so a newly created Session's
// generated ID has to be attached afterwards.
func (r *Runner) retargetHandle(handle *runHandle, sessionID string) {
	r.runs.Move(handle, handle.sessionID, sessionID)
	handle.sessionID = sessionID
}

// unregisterHandle drops an admitted Run and its RunID mapping.
func (r *Runner) unregisterHandle(handle *runHandle) {
	handle.finish()
	defer handle.overOnce.Do(func() { close(handle.over) })
	r.runs.Remove(handle, handle.sessionID)
}
