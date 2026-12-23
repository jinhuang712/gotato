package window

import (
	"fmt"
	"image"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/core"
)

// briefRun is the sample conversation at the brief level in a tester, its
// Run stopped at an Event, with the Events after it still to play.
type briefRun struct {
	a      *App
	cv     *conversation
	tt     *ui.Tester
	events []core.Event
	at     int
}

// newBriefRun builds the sample at the brief level, played up to the first
// Event stop says, the sidebar hidden so the conversation alone says
// Working, in a tester built with opts.
func newBriefRun(t *testing.T, stop func(e core.Event) bool, opts ui.TesterOptions) *briefRun {
	t.Helper()
	events := sampleEventsOf(t, recapScripts(t), longReadTools())
	at := len(events)
	for i, e := range events {
		if stop != nil && stop(e) {
			at = i + 1
			break
		}
	}
	a, cv := conversationOf(events, stop)
	setDetail(a, detailBrief)
	a.room.sidebarHidden.Set(true)
	tt := ui.NewTesterWith(a.View, snapWidth, sheetHeight, opts)
	tt.SetScale(snapScale)
	settle(tt)
	return &briefRun{a: a, cv: cv, tt: tt, events: events, at: at}
}

// playUntil plays the Events up to the first one stop says, and draws a
// frame of them.
func (r *briefRun) playUntil(stop func(e core.Event) bool) {
	state := r.cv.live.Peek()
	for r.at < len(r.events) {
		e := r.events[r.at]
		r.at++
		state.Apply(e)
		if stop(e) {
			break
		}
	}
	r.cv.live.Notify()
	r.tt.Frame()
}

// shows reports whether the window shows the tool call recap of the call id.
func (r *briefRun) shows(id string) bool {
	_, ok := r.tt.Find(sampleRecaps[id])
	return ok
}

// startedCall says whether an Event starts the call id.
func startedCall(id string) func(e core.Event) bool {
	return func(e core.Event) bool {
		s, ok := e.(core.ToolStarted)
		return ok && string(s.CallID) == id
	}
}

// committedCall says whether an Event commits the result of the call id.
func committedCall(id string) func(e core.Event) bool {
	return func(e core.Event) bool {
		c, ok := e.(core.ToolResultCommitted)
		return ok && string(c.CallID) == id
	}
}

// firstThought says whether an Event carries a piece of the model's
// thinking, the first of the Run comes before any call.
func firstThought(e core.Event) bool {
	_, ok := e.(core.ReasoningDelta)
	return ok
}

// At the brief level live work is one line under Working, the newest call:
// the next call rolls up over it, and once it has rolled the one before is
// gone.
func TestBriefLiveWorkRollsToTheNewestCall(t *testing.T) {
	r := newBriefRun(t, committedCall("c2"), ui.TesterOptions{})
	if !r.shows("c2") {
		t.Fatalf("the live line does not show the first call: %q", r.tt.Texts())
	}
	r.playUntil(startedCall("c4"))
	r.tt.Advance(foldTime / 2)
	if !r.shows("c2") || !r.shows("c4") {
		t.Errorf("half way, the roll does not show both calls: %q", r.tt.Texts())
	}
	settle(r.tt)
	if r.shows("c2") || !r.shows("c4") {
		t.Errorf("once rolled, the line does not show the newest call alone: %q", r.tt.Texts())
	}
}

// With the system's Reduce Motion on, the next call takes the line at once.
func TestBriefLiveWorkSwapsAtOnceWithReduceMotion(t *testing.T) {
	r := newBriefRun(t, committedCall("c2"), ui.TesterOptions{ReduceMotion: true})
	r.playUntil(startedCall("c4"))
	if r.shows("c2") || !r.shows("c4") {
		t.Errorf("with Reduce Motion the line did not swap at once: %q", r.tt.Texts())
	}
}

// Before the first call, live work at the brief level is the Working line
// alone: the thought stays in the fold.
func TestBriefLiveWorkHasNoLineBeforeACall(t *testing.T) {
	r := newBriefRun(t, firstThought, ui.TesterOptions{})
	if !r.tt.HasExactText("Working") || r.tt.HasExactText("Thinking") || r.tt.HasExactText("Thought") {
		t.Errorf("the brief live work is not the Working line alone: %q", r.tt.Texts())
	}
}

// As the Run ends, the one line of brief work folds away rather than vanish.
func TestBriefLiveWorkFoldsAwayAsTheRunEnds(t *testing.T) {
	r := newBriefRun(t, lastToolResult, ui.TesterOptions{})
	r.playUntil(func(core.Event) bool { return false })
	r.tt.Advance(foldTime / 4)
	if !r.shows("c6") {
		t.Errorf("the line vanished as the Run ended: %q", r.tt.Texts())
	}
	settle(r.tt)
	if r.shows("c6") {
		t.Errorf("the line stays once the Run is over: %q", r.tt.Texts())
	}
}

// A click on Working unfolds every line of live brief work, and they stay
// open once the Run is over.
func TestWorkingUnfoldsBriefLiveWork(t *testing.T) {
	r := newBriefRun(t, startedCall("c4"), ui.TesterOptions{})
	if err := r.tt.Click("Working"); err != nil {
		t.Fatal(err)
	}
	settle(r.tt)
	if !r.shows("c2") || !r.shows("c4") {
		t.Fatalf("the unfolded work does not show every call: %q", r.tt.Texts())
	}
	r.playUntil(func(core.Event) bool { return false })
	settle(r.tt)
	if !r.shows("c2") || !r.shows("c6") {
		t.Errorf("the work the person unfolded folded as the Run ended: %q", r.tt.Texts())
	}
}

// The frames of a Run at the brief level, as a sheet of the look draws them:
// each the conversation's work alone, and one the whole window with the work
// ringed.
func TestSnapshotBriefLiveWork(t *testing.T) {
	dir := os.Getenv(snapshotDir)
	// It draws only for a sheet; the tests above check what each frame shows.
	if dir == "" {
		return
	}
	shot := func(r *briefRun, name string) { ringShot(t, r.tt, filepath.Join(dir, name), workRing(t, r.tt)) }
	shot(newBriefRun(t, firstThought, ui.TesterOptions{}), "roll-1-thinking")
	shot(newBriefRun(t, startedCall("c2"), ui.TesterOptions{}), "roll-2-first-call")
	r := newBriefRun(t, committedCall("c2"), ui.TesterOptions{})
	r.playUntil(startedCall("c4"))
	r.tt.Advance(foldTime / 8)
	shot(r, "roll-3-rolling")
	settle(r.tt)
	shot(r, "roll-4-next-call")
	if err := r.tt.Click("Working"); err != nil {
		t.Fatal(err)
	}
	settle(r.tt)
	shot(r, "roll-5-unfolded")
	shot(newBriefRun(t, nil, ui.TesterOptions{}), "roll-6-ended")
}

// workRing is the part of the window, in pixels, under the person's message
// where its work stands.
func workRing(t *testing.T, tt *ui.Tester) image.Rectangle {
	t.Helper()
	asked, ok := tt.Find("Split chat.go so the window only draws. Keep the tests green.")
	if !ok {
		t.Fatalf("no message to ring the work under: %q", tt.Texts())
	}
	right, top := asked.X+asked.W+24, asked.Y+asked.H+20
	return image.Rect(int(right-700)*snapScale, int(top)*snapScale, int(right)*snapScale, int(top+150)*snapScale)
}

// The motion of brief live work, frame by frame at 60 frames a second, as a
// sheet plays it: the first call coming, the roll to the next, the person
// unfolding the work, and the Run ending.
func TestSnapshotBriefLiveMotion(t *testing.T) {
	dir := os.Getenv(snapshotDir)
	// It draws only for a sheet; the tests above check what each frame shows.
	if dir == "" {
		return
	}
	dir = filepath.Join(dir, "motion")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	never := func(core.Event) bool { return false }
	r := newBriefRun(t, firstThought, ui.TesterOptions{})
	motionFrames(t, r, filepath.Join(dir, "1-first-call"), func() { r.playUntil(startedCall("c2")) })
	r = newBriefRun(t, committedCall("c2"), ui.TesterOptions{})
	motionFrames(t, r, filepath.Join(dir, "2-roll"), func() { r.playUntil(startedCall("c4")) })
	r = newBriefRun(t, startedCall("c4"), ui.TesterOptions{})
	motionFrames(t, r, filepath.Join(dir, "3-unfold"), func() {
		if err := r.tt.Click("Working"); err != nil {
			t.Fatal(err)
		}
		r.tt.Frame()
	})
	r = newBriefRun(t, lastToolResult, ui.TesterOptions{})
	motionFrames(t, r, filepath.Join(dir, "4-end"), func() { r.playUntil(never) })
}

// The frames of a motion: some still before what moves it, and enough after
// for the longest motion of the window to end.
const (
	framesBefore = 6
	framesAfter  = 36
	// motionHeight is how much of the stream a frame holds, in points.
	motionHeight = 400
)

// motionFrames writes the work of r as path-NNN.png, one frame each sixtieth
// of a second, from a little before act to past where its motion ends. The
// part of the window it writes stays where it was before act.
func motionFrames(t *testing.T, r *briefRun, path string, act func()) {
	t.Helper()
	work := workRing(t, r.tt)
	// Taller than the work, from the top of the stream, so the message that
	// glides stays in the frames.
	ring := image.Rect(work.Min.X, headerHeight*snapScale, work.Max.X, (headerHeight+motionHeight)*snapScale)
	n := 0
	write := func() {
		img := image.NewRGBA(ring.Sub(ring.Min))
		src := r.tt.Image()
		for y := range ring.Dy() {
			for x := range ring.Dx() {
				img.Set(x, y, src.At(ring.Min.X+x, ring.Min.Y+y))
			}
		}
		writePNG(t, fmt.Sprintf("%s-%03d.png", path, n), img)
		n++
	}
	for range framesBefore {
		write()
		r.tt.Advance(time.Second / 60)
	}
	act()
	for range framesAfter {
		write()
		r.tt.Advance(time.Second / 60)
	}
}
