package window

import (
	"context"
	"errors"
	"time"
)

// errNoDaemon answers every call of a window whose Daemon did not start.
var errNoDaemon = errors.New("the Daemon did not start")

// daemon is how the window asks the Daemon: off the UI thread, for as long as
// the window is open, with the answer taken back on the UI thread.
type daemon struct {
	// Backend holds the calls. It is nil for a window with nothing behind it.
	Backend

	// ctx ends when the window closes, and with it every call.
	ctx context.Context
	// post runs a function on the UI thread and redraws. It also takes back
	// what else the window waited for off that thread, such as a file dialog.
	post func(fn func())
	// reads counts how often the window asked for the Daemon's state and
	// catalog. It is touched on the UI thread alone.
	reads int
}

// ask runs call off the UI thread, and then with its answer on it. With no
// Daemon the answer is errNoDaemon.
func ask[T any](d *daemon, call func(ctx context.Context) (T, error), then func(answer T, err error)) {
	go func() {
		var answer T
		err := errNoDaemon
		// [CONTRACT] a window with no Daemon opens and says so, and a change made in it is refused.
		if d.Backend != nil {
			answer, err = call(d.ctx)
		}
		d.post(func() { then(answer, err) })
	}()
}

// tell is ask for a call that answers only whether it was done.
func tell(d *daemon, call func(ctx context.Context) error, then func(err error)) {
	go func() {
		err := errNoDaemon
		if d.Backend != nil {
			err = call(d.ctx)
		}
		d.post(func() { then(err) })
	}()
}

// every runs do on the UI thread at each interval until ctx ends.
func (d *daemon) every(ctx context.Context, interval time.Duration, do func()) {
	go func() {
		tick := time.NewTicker(interval)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				d.post(func() {
					if ctx.Err() == nil {
						do()
					}
				})
			}
		}
	}()
}
