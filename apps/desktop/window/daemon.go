package window

import "context"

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
}

// ask runs call off the UI thread, and then with its answer on it.
func ask[T any](d daemon, call func(ctx context.Context) (T, error), then func(answer T, err error)) {
	go func() {
		answer, err := call(d.ctx)
		d.post(func() { then(answer, err) })
	}()
}

// tell is ask for a call that answers only whether it was done.
func tell(d daemon, call func(ctx context.Context) error, then func(err error)) {
	go func() {
		err := call(d.ctx)
		d.post(func() { then(err) })
	}()
}
