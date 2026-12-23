package host

import (
	"slices"
	"sync"

	"github.com/jinhuang712/gotato/core"
)

// pauseAsk is a pause that names no Run, from the moment it is asked for until
// a Run has taken it or its caller stops waiting.
type pauseAsk struct {
	key string
	// refused says why the pause may not be made any more, nil while it may.
	refused func() error
	// answered is closed once a Run took the pause; state and err are its answer.
	answered chan struct{}
	state    core.PauseState
	err      error
}

// hasAnswer reports whether a Run took the pause, or it was refused.
func (a *pauseAsk) hasAnswer() bool {
	select {
	case <-a.answered:
		return true
	default:
		return false
	}
}

// pauseAsks holds the pauses that wait for a Run to take them, by Session. The
// Runs of a Session share them, so the next one to begin takes them all,
// whichever request started it, before it calls the model.
//
// Lock order: the lock of a runHandle, Runner.pauseMu, mu, then the locks of the
// live Session that no write holds.
type pauseAsks struct {
	mu        sync.Mutex
	bySession map[string][]*pauseAsk
}

// add makes ask wait for a Run of the Session.
func (a *pauseAsks) add(sessionID string, ask *pauseAsk) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.bySession == nil {
		a.bySession = map[string][]*pauseAsk{}
	}
	a.bySession[sessionID] = append(a.bySession[sessionID], ask)
}

// drop ends the wait of ask, and reports whether it has its answer.
func (a *pauseAsks) drop(sessionID string, ask *pauseAsk) (answered bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	left := slices.DeleteFunc(a.bySession[sessionID], func(other *pauseAsk) bool { return other == ask })
	a.keepLocked(sessionID, left)
	return ask.hasAnswer()
}

// offer gives the Run going on live every pause that waits on the Session, and
// answers those that may not be made any more. A pause that the Run cannot take,
// since it has not begun or is over, waits on.
// [CONCURRENCY] a pause is taken once, under mu, by the Run its caller found or by the next one to begin.
func (a *pauseAsks) offer(sessionID string, live *core.Session) {
	a.mu.Lock()
	defer a.mu.Unlock()
	left := slices.DeleteFunc(a.bySession[sessionID], func(ask *pauseAsk) bool {
		state, err := core.PauseState{}, ask.refused()
		if err == nil {
			if state, err = live.Pause("", ask.key); gone(err) {
				return false
			}
		}
		ask.state, ask.err = state, err
		close(ask.answered)
		return true
	})
	a.keepLocked(sessionID, left)
}

// keepLocked replaces the pauses that wait on the Session. The caller holds mu.
func (a *pauseAsks) keepLocked(sessionID string, asks []*pauseAsk) {
	if len(asks) == 0 {
		delete(a.bySession, sessionID)
		return
	}
	a.bySession[sessionID] = asks
}
