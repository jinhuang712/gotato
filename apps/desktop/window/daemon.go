package window

import (
	"context"
	"errors"
	"sync"
	"time"
)

// errNoDaemon refuses a change in a window whose Daemon did not start.
var errNoDaemon = errors.New("the Daemon did not start")

// daemon is how the window asks the Daemon: off the UI thread, with the answer
// taken back on it. A call is given the Backend, and nobody else holds it, so
// none can reach a Daemon that is not there.
type daemon struct {
	backend Backend

	// ctx ends when the window closes, or when what asks is gone, and with it
	// every call. An answer that comes later is dropped.
	ctx context.Context
	// post runs a function on the UI thread and redraws. It also takes back
	// what else the window waited for off that thread, such as a file dialog.
	post func(fn func())
	// underWay counts the changes that the Daemon has not answered.
	underWay *sync.WaitGroup
	// links counts how often the window connected to the Daemon.
	links *int
}

// newDaemon is a Daemon asked through backend, nil when it did not start, whose
// calls end with ctx.
func newDaemon(ctx context.Context, backend Backend, post func(fn func())) *daemon {
	return &daemon{backend: backend, ctx: ctx, post: post, underWay: new(sync.WaitGroup), links: new(int)}
}

// within is the same Daemon for calls that end with ctx.
func (d *daemon) within(ctx context.Context) *daemon {
	same := *d
	same.ctx = ctx
	return &same
}

// reach hands out the Backend to what follows the Daemon or calls it in an
// order of its own. There is none in a window whose Daemon did not start.
func (d *daemon) reach() (Backend, bool) { return d.backend, d.backend != nil }

// daemonCall is one question to the Daemon. A method of the Backend with nothing to
// say but its context is one: Backend.Tasks.
type daemonCall[T any] func(daemon Backend, ctx context.Context) (T, error)

// fetch reads from the Daemon off the UI thread, and runs then with the answer
// on it. With no Daemon nothing happens: the window has said so already.
func fetch[T any](d *daemon, read daemonCall[T], then func(answer T, err error)) {
	backend, ok := d.reach()
	// [LIVENESS] what closed does not go on asking a Daemon that its calls no longer reach.
	if !ok || d.ctx.Err() != nil {
		return
	}
	go func() {
		answer, err := read(backend, d.ctx)
		d.answer(func() { then(answer, err) })
	}()
}

// ask is fetch for a change that has an answer.
func ask[T any](d *daemon, change daemonCall[T], then func(answer T, err error)) {
	askInOrder(d, new(line), change, then)
}

// askInOrder is ask for a change that waits for those before it in l.
func askInOrder[T any](d *daemon, l *line, change daemonCall[T], then func(answer T, err error)) {
	d.inOrder(l, func() {
		var answer T
		err := errNoDaemon
		// [CONTRACT] a window with no Daemon opens and says so, and a change made in it is refused.
		if backend, ok := d.reach(); ok {
			answer, err = change(backend, d.ctx)
		}
		d.answer(func() { then(answer, err) })
	})
}

// tell is ask for a change that the Daemon only takes or refuses.
func tell(d *daemon, change func(daemon Backend, ctx context.Context) error, then func(err error)) {
	tellInOrder(d, new(line), change, then)
}

// tellInOrder is tell for a change that waits for those before it in l.
func tellInOrder(d *daemon, l *line, change func(daemon Backend, ctx context.Context) error, then func(err error)) {
	askInOrder(d, l, func(daemon Backend, ctx context.Context) (struct{}, error) {
		return struct{}{}, change(daemon, ctx)
	}, func(_ struct{}, err error) { then(err) })
}

// answer runs take on the UI thread.
//
// [LIVENESS] what asked may be gone by then, and its answer goes with it.
func (d *daemon) answer(take func()) {
	d.post(func() {
		if d.ctx.Err() == nil {
			take()
		}
	})
}

// every runs do on the UI thread at each interval until d's context ends.
func (d *daemon) every(interval time.Duration, do func()) {
	go func() {
		tick := time.NewTicker(interval)
		defer tick.Stop()
		for {
			select {
			case <-d.ctx.Done():
				return
			case <-tick.C:
				d.answer(do)
			}
		}
	}()
}

// asking tells the answer to the last of several questions from the answers to
// those before it. It is used on the UI thread alone.
type asking struct{ stop context.CancelFunc }

// next ends the question before this one, and is the Daemon to ask this one.
func (l *asking) next(d *daemon) *daemon {
	l.drop()
	ctx, stop := context.WithCancel(d.ctx)
	l.stop = stop
	return d.within(ctx)
}

// drop ends the question under way, whose answer then changes nothing.
func (l *asking) drop() {
	if l.stop != nil {
		l.stop()
		l.stop = nil
	}
}

// waits reports whether a question is under way.
func (l *asking) waits() bool { return l.stop != nil }
