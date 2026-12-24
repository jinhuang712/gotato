package host

import (
	"context"
	"errors"
	"slices"
	"sync"
)

// sessionLocks serializes Runs per Session inside one process. Continuity
// lives in the Store, so this lock only keeps two Runs of this Instance from
// writing one Record at once; between Instances the Claim in the Record does it.
type sessionLocks struct {
	mu    sync.Mutex
	locks map[string]*sessionLock
}

type sessionLock struct {
	held bool
	// waiters is a FIFO of channels. release closes the head, transferring the
	// held lock to that waiter, so a busy Session cannot starve a queued Run.
	waiters []chan struct{}
}

func newSessionLocks() *sessionLocks { return &sessionLocks{locks: map[string]*sessionLock{}} }

// tryAcquire takes the lock for id, or fails with ErrBusy when the Session is
// busy.
func (l *sessionLocks) tryAcquire(id string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, taken := l.takeLocked(id); !taken {
		return ErrBusy
	}
	return nil
}

// isHeld reports whether the Session is busy.
func (l *sessionLocks) isHeld(id string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.locks[id] != nil
}

// acquire takes the lock for id. When the Session is busy it calls onWait, and
// waits until the lock frees or ctx ends.
func (l *sessionLocks) acquire(ctx context.Context, id string, onWait func()) error {
	l.mu.Lock()
	lock, taken := l.takeLocked(id)
	if taken {
		l.mu.Unlock()
		return nil
	}
	ready := make(chan struct{})
	lock.waiters = append(lock.waiters, ready)
	l.mu.Unlock()
	onWait()
	select {
	case <-ready:
		// release handed the lock to this waiter. Honour a cancellation that
		// arrived meanwhile, without leaking the lock.
		if err := ctx.Err(); err != nil {
			l.release(id)
			return err
		}
		return nil
	case <-ctx.Done():
		if !l.dropWaiter(lock, ready) {
			// release already granted ownership; hand it on.
			l.release(id)
		}
		return ctx.Err()
	}
}

// takeLocked returns the lock for id, made when there is none, and takes it
// when it is free: a lock that somebody waits for is held. The caller holds
// l.mu.
func (l *sessionLocks) takeLocked(id string) (*sessionLock, bool) {
	lock := l.locks[id]
	if lock == nil {
		lock = &sessionLock{}
		l.locks[id] = lock
	}
	if !lock.held {
		lock.held = true
		return lock, true
	}
	return lock, false
}

// dropWaiter takes the waiter ready off the lock's queue, and reports whether
// it was still there.
func (l *sessionLocks) dropWaiter(lock *sessionLock, ready chan struct{}) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	i := slices.Index(lock.waiters, ready)
	if i < 0 {
		return false
	}
	lock.waiters = slices.Delete(lock.waiters, i, i+1)
	return true
}

// release hands the lock for id, which the caller holds, to the waiter that has
// waited longest, or frees it.
func (l *sessionLocks) release(id string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	lock := l.locks[id]
	if len(lock.waiters) > 0 {
		next := lock.waiters[0]
		lock.waiters = lock.waiters[1:]
		close(next) // ownership transfers; held stays true
		return
	}
	delete(l.locks, id)
}

// sessionLock runs fn while holding the Session's single-flight lock. Every
// change of a Session goes through it: a Run, and each change between two Runs.
// queue decides whether a busy Session fails (ErrBusy) or the caller waits.
func (r *Runner) sessionLock(ctx context.Context, sessionID string, queue QueuePolicy, fn func() error) error {
	// A drain waits for this caller.
	defer r.runs.Enter()()
	// It runs once the lock and the hold are let go, so the compaction finds the
	// Session free.
	defer r.compactPastCeiling(sessionID)
	defer r.recaps.use(sessionID)()
	unhold, err := r.holdWarm(ctx, sessionID)
	if err != nil {
		return err
	}
	defer unhold()
	onWait := func() {
		r.announce(RunWaiting{Header: sessionHeader(sessionID), Why: RunWaitingWhyBusy}, "")
	}
	if queue == QueuePolicyWait {
		err = r.locks.acquire(ctx, sessionID, onWait)
	} else {
		err = r.locks.tryAcquire(sessionID)
	}
	if err != nil {
		if errors.Is(err, ErrBusy) {
			r.announce(RunRejected{Header: sessionHeader(sessionID), Why: RunRejectedWhyBusy}, "")
		}
		return err
	}
	defer r.locks.release(sessionID)
	return fn()
}
