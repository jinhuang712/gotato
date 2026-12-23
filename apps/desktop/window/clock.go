package window

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// clock gives the present time.
type clock func() time.Time

// zone is the time zone the window writes clock times in.
func (now clock) zone() *time.Location { return now().Location() }

// everySecond is the present time, set once a second for as long as the
// component calling it lasts: a running task's time counts on by it.
func (now clock) everySecond() ui.Reader[time.Time] {
	c := ui.Current()
	at := ui.NewSignal(now())
	var cancel func()
	var tick func()
	tick = func() {
		at.Set(now())
		cancel = c.After(time.Second, tick)
	}
	cancel = c.After(time.Second, tick)
	ui.OnCleanup(func() { cancel() })
	return at
}

// followDay is the present time as of the last midnight that passed.
func (now clock) followDay() ui.Reader[time.Time] {
	c := ui.Current()
	at := ui.NewSignal(now())
	cancel := func() {}
	ui.OnCleanup(func() { cancel() })
	var wait func()
	wait = func() {
		cancel = c.After(untilMidnight(now()), func() {
			at.Set(now())
			wait()
		})
	}
	wait()
	return at
}

// ticking returns a text of how long ago since was, as seconds writes it,
// which is written again as each second passes for as long as what calls it
// shows.
func (now clock) ticking(since func() time.Time) func() string {
	c := ui.Current()
	at := ui.NewSignal(now())
	var cancel func()
	var tick func()
	next := func(present time.Time) {
		took := present.Sub(ui.Untrack(since))
		cancel = c.After(time.Second-took%time.Second, tick)
	}
	tick = func() {
		present := now()
		at.Set(present)
		next(present)
	}
	next(at.Peek())
	ui.OnCleanup(func() { cancel() })
	return func() string { return seconds(at.Get().Sub(since())) }
}
