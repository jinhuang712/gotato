package window

import (
	"context"
	"time"
)

// line is changes that the Daemon takes one after the other, in the order the
// person made them, such as the messages of one conversation or the turns of one
// switch. The zero line is empty.
type line struct {
	// lastSent is closed once the Daemon answered the last change of the line. It
	// is nil before the first.
	lastSent chan struct{}
}

// takeTurn puts a change in line behind those the person made before it. It waits
// for its turn off the UI thread, and what turn gives lets the next one go.
func (l *line) takeTurn() (turn func() (done func())) {
	before, last := l.lastSent, make(chan struct{})
	l.lastSent = last
	return func() func() {
		if before != nil {
			<-before
		}
		return func() { close(last) }
	}
}

// inOrder runs send, which makes a change, off the UI thread and after the
// Daemon answered those before it in l.
func (d *daemon) inOrder(l *line, send func()) {
	turn := l.takeTurn()
	d.underWay.Go(func() {
		defer turn()()
		send()
	})
}

// closeWait is the longest that closing the window waits for the Daemon.
const closeWait = 2 * time.Second

// finish waits until the Daemon answered every change under way, those that wait
// in a line too, and no longer than ctx. It is called once the person makes no
// more.
//
// [DATA-LOSS] the message or the setting that the person made last would end with the window.
func (d *daemon) finish(ctx context.Context) {
	taken := make(chan struct{})
	go func() {
		defer close(taken)
		d.underWay.Wait()
	}()
	select {
	case <-taken:
	case <-ctx.Done():
	}
}
