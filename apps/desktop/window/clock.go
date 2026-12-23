package window

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// clock gives the present time.
type clock func() time.Time

// zone is the time zone the window writes clock times in.
func (now clock) zone() *time.Location { return now().Location() }

// again is the present time, set anew each time that wait of it has passed, for as
// long as the component calling it lasts.
func (now clock) again(wait func(present time.Time) time.Duration) ui.Reader[time.Time] {
	c := ui.Current()
	at := ui.NewSignal(now())
	var rest pause
	ui.OnCleanup(rest.end)
	var next func()
	next = func() {
		rest.after(c, wait(at.Peek()), func() {
			at.Set(now())
			next()
		})
	}
	next()
	return at
}

// everySecond is the present time, set once a second: a running task's time
// counts on by it.
func (now clock) everySecond() ui.Reader[time.Time] {
	return now.again(func(time.Time) time.Duration { return time.Second })
}

// followDay is the present time as of the last midnight that passed.
func (now clock) followDay() ui.Reader[time.Time] { return now.again(untilMidnight) }

// ticking returns a text of how long ago since was, as seconds writes it,
// which is written again as each second passes for as long as what calls it
// shows.
func (now clock) ticking(since func() time.Time) func() string {
	at := now.again(func(present time.Time) time.Duration {
		return time.Second - present.Sub(ui.Untrack(since))%time.Second
	})
	return func() string { return seconds(at.Get().Sub(since())) }
}

// pause is a wait that ends in a call, at most one at a time. The zero pause waits
// for nothing.
type pause struct{ stop func() }

// after calls do once wait has passed, in place of what the pause waited for.
func (p *pause) after(c *ui.Context, wait time.Duration, do func()) {
	p.end()
	p.stop = c.After(wait, func() {
		p.stop = nil
		do()
	})
}

// end drops the call the pause waits to make.
func (p *pause) end() {
	if p.stop != nil {
		p.stop()
		p.stop = nil
	}
}

// waits reports whether a call is still to come.
func (p *pause) waits() bool { return p.stop != nil }
