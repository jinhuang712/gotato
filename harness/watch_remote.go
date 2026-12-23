package harness

import (
	"context"
	"sync"
	"time"
)

const (
	// remoteWatchMaxBackoff caps exponential backoff on transient store or
	// liveness errors while polling Session ownership.
	remoteWatchMaxBackoff = 10 * time.Second
	// remoteWatchPollTimeout bounds a single remote ownership poll.
	remoteWatchPollTimeout = 5 * time.Second
)

// remoteWatchers shares one ownership-polling goroutine per Session across
// any number of concurrent SSE stream viewers. Transient store/liveness errors
// trigger backoff instead of disconnecting viewers with spurious moved events.
type remoteWatchers struct {
	parent   context.Context
	interval time.Duration
	poll     func(context.Context, string) (string, error)

	mu       sync.Mutex
	sessions map[string]*sessionWatcher
}

type remoteSub struct {
	source string
	move   context.CancelFunc
}

type sessionWatcher struct {
	cancel context.CancelFunc
	subs   map[*remoteSub]struct{}
}

func newRemoteWatchers(parent context.Context, interval time.Duration, poll func(context.Context, string) (string, error)) *remoteWatchers {
	return &remoteWatchers{
		parent:   parent,
		interval: interval,
		poll:     poll,
		sessions: map[string]*sessionWatcher{},
	}
}

// watch subscribes a stream currently reading from source ("" for local, or a
// peer HTTP address) and returns an unsubscribe func to call when the stream
// closes. Calling unsubscribe drops the shared poller once no viewers remain.
func (w *remoteWatchers) watch(id, source string, move context.CancelFunc) func() {
	if w == nil || w.interval <= 0 {
		return func() {}
	}
	sub := &remoteSub{source: source, move: move}
	w.mu.Lock()
	sw := w.sessions[id]
	if sw == nil {
		ctx, cancel := context.WithCancel(w.parent)
		sw = &sessionWatcher{cancel: cancel, subs: map[*remoteSub]struct{}{}}
		w.sessions[id] = sw
		go w.run(ctx, id, sw)
	}
	sw.subs[sub] = struct{}{}
	w.mu.Unlock()

	var once sync.Once
	return func() {
		once.Do(func() { w.unwatch(id, sw, sub) })
	}
}

func (w *remoteWatchers) unwatch(id string, sw *sessionWatcher, sub *remoteSub) {
	w.mu.Lock()
	delete(sw.subs, sub)
	empty := len(sw.subs) == 0
	if empty && w.sessions[id] == sw {
		delete(w.sessions, id)
	}
	w.mu.Unlock()
	if empty {
		sw.cancel()
	}
}

// run has the streams of the Session move once its writer does.
// [LIVENESS] a look that fails moves none: it is only made again, less and less often.
func (w *remoteWatchers) run(ctx context.Context, id string, sw *sessionWatcher) {
	for wait := w.interval; sleep(ctx, wait) == nil; {
		addr, err := w.look(ctx, id)
		if err != nil {
			wait = min(max(wait*2, w.interval), remoteWatchMaxBackoff)
			continue
		}
		wait = w.interval
		w.notifyMoved(id, sw, addr)
	}
}

// look asks once where the Session runs.
func (w *remoteWatchers) look(ctx context.Context, id string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, remoteWatchPollTimeout)
	defer cancel()
	return w.poll(ctx, id)
}

func (w *remoteWatchers) notifyMoved(id string, sw *sessionWatcher, currentAddr string) {
	w.mu.Lock()
	var toMove []context.CancelFunc
	for sub := range sw.subs {
		if sub.source != currentAddr {
			toMove = append(toMove, sub.move)
			delete(sw.subs, sub)
		}
	}
	empty := len(sw.subs) == 0
	if empty && w.sessions[id] == sw {
		delete(w.sessions, id)
	}
	w.mu.Unlock()
	if empty {
		sw.cancel()
	}
	for _, move := range toMove {
		move()
	}
}
