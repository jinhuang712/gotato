package window

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/jinhuang712/gotato/core"

	"github.com/jinhuang712/gotato/harness/contract"
)

// quietRig is a window that changes only as its cards do: no Run goes, and the
// composer has no caret, and no task counts its time. Its clock stands after the last request by what clock
// holds, and the cache ends an hour after that request.
type quietRig struct {
	*cardRig

	clock time.Duration
}

// newQuiet is the usage conversation in a window with nothing that moves of
// itself, the clock 18 minutes after the last request.
func newQuiet(t *testing.T) *quietRig {
	t.Helper()
	a, _ := usageApp(t)
	return quietOf(t, a, 18*time.Minute)
}

// quietOf quiets a window of an App and sets its clock the given time after
// the App's last request.
func quietOf(t *testing.T, a *App, after time.Duration) *quietRig {
	t.Helper()
	requests := a.convs.current().state().Requests()
	last := requests[len(requests)-1].StartedAt
	c := &quietRig{cardRig: rigOf(t, a), clock: after}
	a.cfg.Now = func() time.Time { return last.Add(c.clock) }
	a.convs.sessions.hear([]contract.SessionInfo{{ID: "s1", Title: "A task", UpdatedAt: last.Add(-48 * time.Hour)}})
	// A task that runs counts its seconds, which is a timer of its own.
	a.tasks.hear(nil)
	c.tt.ClickAt(ui.Point{X: 100, Y: 600})
	c.moved()
	// The click moved the pointer over the sidebar's list, which holds its
	// order with a timer until the pointer has rested.
	c.tt.Advance(holdRest)
	return c
}

// moved tells the cache the clock moved, which the window learns of from the
// timer it set, and lets everything settle.
func (c *quietRig) moved() {
	c.app.usage.tick.Set(c.app.usage.tick.Peek() + 1)
	settle(c.tt)
}

// frames counts the frames the window drew while it moved on by d.
func (c *quietRig) frames(d time.Duration) int {
	before := c.tt.Stats().Frames
	c.tt.Advance(d)
	return c.tt.Stats().Frames - before
}

// says reports whether the card of the cache shows a text.
func (c *quietRig) says(text string) bool { return slices.Contains(c.cardTexts("Cache card"), text) }

// changesIn is how long until the card says another time.
func (c *quietRig) changesIn() time.Duration {
	return c.app.usage.ends.Peek().Until.Sub(c.app.now())
}

// The card says how long the cache lasts after its last request, and sets one
// timer for the next time that text changes: no ticker, and no frame between.
func TestTheCountdownSetsOneTimerAndNoTicker(t *testing.T) {
	c := newQuiet(t)
	c.clock = 2 * time.Hour
	c.moved()
	none := c.tt.Timers()
	c.clock = 18*time.Minute + 20*time.Second
	c.moved()
	if next := c.changesIn(); !c.says("42m") || next != 40*time.Second || c.tt.Timers() != none+1 {
		t.Fatalf("the card says %q and its text changes in %v, with %d timers over %d", c.cardTexts("Cache card"), next, c.tt.Timers(), none)
	}
	if n := c.frames(30 * time.Second); n != 0 || !c.says("42m") {
		t.Errorf("%d frames before the time came, and the card says %q", n, c.cardTexts("Cache card"))
	}
	c.clock += 41 * time.Second
	if n := c.frames(12 * time.Second); n == 0 || !c.says("41m") || c.tt.Timers() != none+1 {
		t.Errorf("the timer fired: %d frames, the card says %q, %d timers over %d", n, c.cardTexts("Cache card"), c.tt.Timers(), none)
	}
	if next := c.changesIn(); next != 59*time.Second {
		t.Errorf("the next change is in %v, want 59s", next)
	}
}

// A timer that comes before its time, as after the Mac set its clock back,
// waits for the rest of it.
func TestTheCountdownGoesOnAfterAnEarlyTimer(t *testing.T) {
	c := newQuiet(t)
	c.clock += 59 * time.Second
	c.frames(61 * time.Second)
	if next := c.changesIn(); !c.says("42m") || next != time.Second {
		t.Fatalf("a second early the card says %q and changes in %v", c.cardTexts("Cache card"), next)
	}
	c.clock += time.Second
	c.frames(2 * time.Second)
	if !c.says("41m") {
		t.Errorf("the countdown stands at %q", c.cardTexts("Cache card"))
	}
}

// A cache that ended, or that a compaction ended, sets no timer, and a window
// at rest draws nothing however long it rests.
func TestAnIdleWindowDrawsNothing(t *testing.T) {
	c := newQuiet(t)
	c.clock = 61 * time.Minute
	c.moved()
	none := c.tt.Timers()
	if !c.says("Expired") || !c.app.usage.ends.Peek().Until.IsZero() {
		t.Fatalf("the card says %q", c.cardTexts("Cache card"))
	}
	if n := c.frames(3 * time.Hour); n != 0 || c.tt.Timers() != none {
		t.Errorf("an expired cache: %d frames, %d timers over %d", n, c.tt.Timers(), none)
	}
	c.clock = 18 * time.Minute
	c.moved()
	if c.tt.Timers() != none+1 {
		t.Fatalf("a cache that lasts sets %d timers over %d", c.tt.Timers(), none)
	}
	state := c.app.convs.current().state()
	head := core.NewHeader("s1", "", 0)
	head.Number = state.Head() + 1
	state.Apply(core.CompactionEnded{Header: head, Why: core.CompactionWhyPastCeiling, Compaction: &core.Compaction{At: head.Time, TokensBefore: 90_000, TokensAfter: 20_000}})
	c.app.convs.current().live.Notify()
	settle(c.tt)
	if !c.says("Compacted") || c.tt.Timers() != none || c.frames(time.Hour) != 0 {
		t.Errorf("after a compaction the card says %q, with %d timers over %d", c.cardTexts("Cache card"), c.tt.Timers(), none)
	}
}

// The timer goes with the card in view: a sidebar that is closed sets none, and
// one that opens sets it.
func TestTheCountdownRunsOnlyWhileTheCardIsInView(t *testing.T) {
	c := newQuiet(t)
	c.app.room.overviewShown.Set(false)
	settle(c.tt)
	hidden := c.tt.Timers()
	c.app.room.overviewShown.Set(true)
	settle(c.tt)
	if c.tt.Timers() != hidden+1 {
		t.Errorf("the card in view sets %d timers over %d", c.tt.Timers(), hidden)
	}
	c.putCard(cardCache, placeComposer, cardSmall)
	c.app.room.overviewShown.Set(false)
	settle(c.tt)
	if c.tt.Timers() != hidden+1 {
		t.Errorf("the card over the composer sets %d timers over %d", c.tt.Timers(), hidden)
	}
}

// A person who comes back from Settings reads the time the cache has left now,
// and not what was left as they went there.
func TestTheCountdownIsRightAfterSettings(t *testing.T) {
	c := newQuiet(t)
	for name, want := range map[time.Duration]string{40 * time.Minute: "20m", 2 * time.Hour: "Expired"} {
		c.clock = 18 * time.Minute
		c.moved()
		c.app.ToggleSettings()
		settle(c.tt)
		c.clock = name
		c.app.ToggleSettings()
		settle(c.tt)
		if !c.says(want) {
			t.Errorf("%v after the last request the card says %q, want %s", name, c.cardTexts("Cache card"), want)
		}
	}
}

// A new request sets the timer again at once, from when it started.
func TestANewRequestSetsTheTimerAgain(t *testing.T) {
	a, cv, tail := usageStaged(t)
	c := quietOf(t, a, 61*time.Minute)
	none := c.tt.Timers()
	if !c.says("Expired") {
		t.Fatalf("the card says %q before the request", c.cardTexts("Cache card"))
	}
	// The request started 21 minutes before the clock, and so it leaves 39.
	started := a.cfg.Now().Add(-21 * time.Minute)
	state := cv.live.Peek()
	for _, e := range tail {
		if reply, ok := e.(core.ReplyStarted); ok {
			reply.Time = started
			e = reply
		}
		state.Apply(e)
	}
	cv.live.Notify()
	settle(c.tt)
	if !c.says("39m") || c.tt.Timers() != none+1 {
		t.Errorf("after the request the card says %q, with %d timers over %d", c.cardTexts("Cache card"), c.tt.Timers(), none)
	}
}

func TestOneTimerWhileCacheIsExpanded(t *testing.T) {
	c := newQuiet(t)
	c.app.panes.openInspection(inspectionTarget{card: cardCache})
	settle(c.tt)
	running := c.tt.Timers()
	c.clock = 2 * time.Hour
	c.moved()
	if timers := running - c.tt.Timers(); timers != 1 {
		t.Fatalf("expanded cache has %d countdown timers", timers)
	}
}
