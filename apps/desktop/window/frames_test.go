package window

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/jinhuang712/gotato/core"

	"github.com/jinhuang712/gotato/harness/contract"
)

// onTesterClock has the App's clock read the clock of the tester that runs
// the view it returns, and returns that view. Until the view first runs,
// the App's clock reads as it did.
func onTesterClock(a *App) func() {
	var c *ui.Context
	before := a.cfg.Now
	a.cfg.Now = func() time.Time {
		if c == nil {
			return before()
		}
		return c.Now()
	}
	return func() {
		c = ui.Current()
		a.View()
	}
}

// waitingRun is the sample conversation with a Run that started and has
// done nothing since, drawn offscreen with the App's clock the tester's,
// started at the App's time, and the animation of the start over.
func waitingRun(t *testing.T) *ui.Tester {
	t.Helper()
	a, cv := sampleConversation(t, func(e core.Event) bool {
		_, ok := e.(core.RunStarted)
		return ok
	})
	if !cv.live.Peek().Run().Running {
		t.Fatal("the sample's Run does not go")
	}
	tt := ui.NewTesterWith(onTesterClock(a), snapWidth, snapHeight, ui.TesterOptions{Now: a.cfg.Now()})
	tt.Advance(measureRunStart)
	if _, ok := tt.Find("Working"); !ok {
		t.Fatalf("the window does not show the live line: %q", tt.Texts())
	}
	return tt
}

// waitingFrames is the most frames 10 seconds of a waiting Run may draw:
// the pulse's, the seconds', and the composer's caret's.
const waitingFrames = 150

// A Run that goes with nothing arriving draws few frames: its pulse is slow
// and needs no more than a few a second.
func TestAWaitingRunDrawsFewFrames(t *testing.T) {
	tt := waitingRun(t)
	before := tt.Stats()
	tt.Advance(measureIdle)
	frames := tt.Stats().Frames - before.Frames
	t.Logf("10 s of a waiting Run drew %d frames", frames)
	if frames > waitingFrames {
		t.Errorf("10 s of a waiting Run drew %d frames, more than %d", frames, waitingFrames)
	}
}

// A waiting Run makes no element while it waits: the seconds it shows
// write their text again, and the pulse paints again.
func TestAWaitingRunBuildsOnlyForItsSeconds(t *testing.T) {
	tt := waitingRun(t)
	tt.SetFocused(false)
	before := tt.Stats()
	tt.Advance(measureIdle)
	after := tt.Stats()
	t.Logf("10 s of a waiting Run: %d frames did work, %d elements made, %d bindings ran",
		after.Frames-before.Frames, after.Made-before.Made, after.Bindings-before.Bindings)
	if n := after.Made - before.Made; n != 0 {
		t.Errorf("10 s of a waiting Run made %d elements", n)
	}
	if after.Bindings == before.Bindings {
		t.Error("10 s of a waiting Run wrote its seconds in no binding")
	}
}

// caretBlink is how long the toolkit's caret shows and hides in a blink.
const caretBlink = 530 * time.Millisecond

// An idle window only paints: the dot of the running conversation in the
// sidebar at each step of its pulse, and with the keyboard the caret at
// each blink. It makes no element, and runs no binding but those paints,
// which the tester counts among the bindings.
func TestAnIdleWindowBuildsOnlyForTheCaret(t *testing.T) {
	a, _ := sampleConversation(t, nil)
	tt := ui.NewTesterWith(a.View, snapWidth, snapHeight, ui.TesterOptions{})
	tt.Advance(snapSettle)
	pulses := int(measureIdle / pulseStep)
	for _, focused := range []bool{true, false} {
		tt.SetFocused(focused)
		most := pulses
		if focused {
			most += int(measureIdle/caretBlink) + 1
		}
		before := tt.Stats()
		tt.Advance(measureIdle)
		after := tt.Stats()
		made, ran := after.Made-before.Made, after.Bindings-before.Bindings
		t.Logf("10 idle seconds, keyboard %v: %d frames did work, %d elements made, %d bindings ran",
			focused, after.Frames-before.Frames, made, ran)
		if made != 0 || ran > most {
			t.Errorf("10 idle seconds, keyboard %v, made %d elements and ran %d bindings, more than the %d paints of the pulse and the caret",
				focused, made, ran, most)
		}
	}
}

// With no conversation running and no keyboard, an idle window does
// nothing at all: it draws no frame.
func TestAnIdleWindowWithNothingRunningDrawsNothing(t *testing.T) {
	a, _ := sampleConversation(t, nil)
	still := slices.Clone(a.sessions.Peek())
	for i := range still {
		still[i].Running = false
	}
	a.sessions.Set(still)
	tt := ui.NewTesterWith(a.View, snapWidth, snapHeight, ui.TesterOptions{})
	tt.Advance(snapSettle)
	tt.SetFocused(false)
	before := tt.Stats()
	tt.Advance(measureIdle)
	if after := tt.Stats(); after != before {
		t.Errorf("10 idle seconds with nothing running drew %d frames, made %d elements and ran %d bindings",
			after.Frames-before.Frames, after.Made-before.Made, after.Bindings-before.Bindings)
	}
}

// idleSidebar is the sample conversation drawn offscreen without the
// keyboard, with the App's clock the tester's, started at the App's time,
// and the sidebar holding sessions, their times taken as against fixedNow.
func idleSidebar(t *testing.T, sessions []contract.SessionInfo) *ui.Tester {
	t.Helper()
	a, _ := sampleConversation(t, nil)
	base := a.cfg.Now()
	moved := slices.Clone(sessions)
	for i := range moved {
		moved[i].UpdatedAt = base.Add(moved[i].UpdatedAt.Sub(fixedNow))
	}
	a.sessions.Set(moved)
	tt := ui.NewTesterWith(onTesterClock(a), snapWidth, snapHeight, ui.TesterOptions{Now: base})
	tt.SetFocused(false)
	tt.Advance(snapSettle)
	return tt
}

// The ages in the sidebar follow the clock while the window is idle: a
// minute writes the age that changed and makes no element, and a sidebar
// with no age under an hour runs no binding.
func TestTheSidebarAgesFollowTheClock(t *testing.T) {
	now := func(d time.Duration) time.Time { return fixedNow.Add(-d) }
	tt := idleSidebar(t, []contract.SessionInfo{
		{ID: "s2", Title: "Fix Enter", UpdatedAt: now(0)},
		{ID: "s3", Title: "Measure", UpdatedAt: now(2 * time.Hour)},
	})
	if _, ok := tt.Find("now"); !ok {
		t.Fatalf("the new row does not say now: %q", tt.Texts())
	}
	before := tt.Stats()
	tt.Advance(time.Minute)
	if n := tt.Stats().Made - before.Made; n != 0 {
		t.Errorf("an idle minute made %d elements", n)
	}
	if _, ok := tt.Find("1m"); !ok {
		t.Errorf("the row's age stood still after a minute: %q", tt.Texts())
	}
	tt = idleSidebar(t, []contract.SessionInfo{{ID: "s3", Title: "Measure", UpdatedAt: now(2 * time.Hour)}})
	before = tt.Stats()
	tt.Advance(time.Minute)
	if after := tt.Stats(); after.Made != before.Made || after.Bindings != before.Bindings {
		t.Errorf("an idle minute with no age under an hour made %d elements and ran %d bindings",
			after.Made-before.Made, after.Bindings-before.Bindings)
	}
}
