package window

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

func TestDeepQueueAndLongBannerKeepStopInViewAtHighZoom(t *testing.T) {
	sources := make([]core.MessageSource, 12)
	for i := range sources {
		sources[i] = core.MessageSourceFollowUp
	}
	k := newQueue(t, sources...)
	k.app.room.zoomTo(1.5)
	k.tt.Resize(minWidth, minHeight)
	k.rest()

	stop := findIn(t, k.tt, "Stop")
	if stop.Y+stop.H > float32(minHeight) {
		t.Fatalf("12 queued items at 150%% zoom pushed Stop off-screen: %+v (height %d)", stop, minHeight)
	}

	// Add a 4,000-char error banner on top of the 12 queued items.
	cv := k.app.convs.currentPeek()
	cv.problem.Set("Provider failed: " + strings.Repeat("long error detail ", 220))
	k.rest()

	stop = findIn(t, k.tt, "Stop")
	if stop.Y+stop.H > float32(minHeight) {
		t.Fatalf("long error banner + 12 queued items pushed Stop off-screen: %+v (height %d)", stop, minHeight)
	}

	// Dismiss button clears the problem banner.
	k.clickNamed("Dismiss")
	k.rest()
	if cv.problem.Peek() != "" {
		t.Fatalf("problem banner still set after Dismiss: %q", cv.problem.Peek())
	}
}

func TestStackedDockBlocksKeepStopInViewAt200Zoom(t *testing.T) {
	sources := make([]core.MessageSource, 12)
	for i := range sources {
		sources[i] = core.MessageSourceFollowUp
	}
	k := newQueue(t, sources...)
	k.feed(core.MessageDropped{Header: k.head(), MessageID: "q1", Source: core.MessageSourceFollowUp, Why: "run_ended"})
	cv := k.app.convs.currentPeek()
	cv.problem.Set("Provider failed: " + strings.Repeat("stacked error detail ", 120))
	k.app.room.zoomTo(2)
	minW, minH := k.app.MinSize()
	k.tt.Resize(float32(minW), float32(minH))
	k.rest()

	stop := findIn(t, k.tt, "Stop")
	if stop.Y < 0 || stop.Y+stop.H > float32(minH) {
		t.Fatalf("stacked dock blocks at 200%% zoom pushed Stop off-screen: %+v (window %dx%d)", stop, minW, minH)
	}
	// Dismiss remains visible and clickable in the bounded notices area.
	k.clickNamed("Dismiss")
	k.rest()
	if cv.problem.Peek() != "" {
		t.Fatalf("problem banner stayed after Dismiss at 200%% zoom: %q", cv.problem.Peek())
	}

	// Re-add banner plus pasted attachment and confirm Stop stays on screen.
	cv.problem.Set("Provider failed: " + strings.Repeat("stacked error detail ", 120))
	k.app.draft.focus()
	k.rest()
	k.pasteImage(pngOf(t, 32, 32, teal))
	k.rest()
	stop = findIn(t, k.tt, "Stop")
	if stop.Y < 0 || stop.Y+stop.H > float32(minH) {
		t.Fatalf("stacked dock blocks + attachment at 200%% zoom pushed Stop off-screen: %+v (window %dx%d)", stop, minW, minH)
	}
}

// The queue is as high as its first five messages, whatever each of them holds,
// and the others scroll into view.
func TestTheQueueIsAsHighAsItsFirstFiveMessages(t *testing.T) {
	const words, pictures = 26, 49
	k := newQueue(t, core.MessageSourceSteer, core.MessageSourceSteer)
	k.tt.Resize(snapWidth, snapHeight)
	files := covers(t, 1)
	head := func() float32 { return findIn(t, k.tt, "Queued").Y }
	want := func(rows float32) {
		t.Helper()
		k.rest()
		if got := k.app.dockQueueCap(); got != rows+queueChrome {
			t.Errorf("the queue may be %v high, want %v", got, rows+queueChrome)
		}
	}
	want(2 * words)
	before := head()
	for i, rows := range []float32{2*words + pictures, 2*words + 2*pictures, 2*words + 3*pictures, 2*words + 3*pictures} {
		k.queues(models.MessageID(fmt.Sprint("p", i)), core.MessageSourceSteer, fmt.Sprintf("[Image #1] picture %d", i), files...)
		want(rows)
		if got := before - head(); got != rows-2*words {
			t.Errorf("with %d pictures the queue grew by %v, want %v", i+1, got, rows-2*words)
		}
	}
	first, second := findIn(t, k.tt, "text of q1"), findIn(t, k.tt, "text of q2")
	if second.Y-first.Y != words {
		t.Errorf("a message of words takes %v, want %v", second.Y-first.Y, words)
	}
	if got := findIn(t, k.tt, "picture 1").Y - findIn(t, k.tt, "picture 0").Y; got != pictures {
		t.Errorf("a message with a picture takes %v, want %v", got, pictures)
	}
	list := first.Center()
	k.tt.Scroll(list, 0, snapHeight)
	k.rest()
	stop, last := findIn(t, k.tt, "Stop"), findIn(t, k.tt, "picture 3")
	if last.H == 0 || last.Y < head() || last.Y+last.H > stop.Y {
		t.Errorf("the last message stands at %v once scrolled, over Stop at %v", last, stop)
	}
}

// Pictures in the queue never push Stop out of a low window, nor the notice
// over them out of reach.
func TestQueuedPicturesKeepStopAndNoticesInView(t *testing.T) {
	for _, zoom := range []float32{1, 1.5, 2} {
		k := newQueue(t, core.MessageSourceFollowUp)
		for i, f := range covers(t, 6) {
			k.queues(models.MessageID(fmt.Sprint("p", i)), core.MessageSourceFollowUp, f.Mark(), f)
		}
		k.app.room.zoomTo(zoom)
		width, height := k.app.MinSize()
		k.tt.Resize(float32(width), float32(height))
		k.rest()
		inView := func(what string) {
			t.Helper()
			if stop := findIn(t, k.tt, "Stop"); stop.H == 0 || stop.Y < 0 || stop.Y+stop.H > float32(height) {
				t.Errorf("%v zoom, %s: Stop stands at %v in a window %d high", zoom, what, stop, height)
			}
		}
		inView("pictures alone")
		cv := k.app.convs.currentPeek()
		cv.problem.Set("Provider failed: " + strings.Repeat("long error detail ", 120))
		k.rest()
		inView("under a notice")
		k.clickNamed("Dismiss")
		k.rest()
		if cv.problem.Peek() != "" {
			t.Errorf("%v zoom: the notice over the pictures is out of reach", zoom)
		}
	}
}

func TestDockOrderCardsAboveQueueAboveComposer(t *testing.T) {
	k := newQueue(t, core.MessageSourceFollowUp)
	k.app.prefs.change(func(p *Prefs) {
		p.Cards = p.layout()
		for i := range p.Cards {
			if p.Cards[i].Name == cardContext {
				p.Cards[i].Place, p.Cards[i].Size = placeComposer, cardSmall
			}
		}
	})
	cv := k.app.convs.currentPeek()
	cv.problem.Set("Short notice")
	k.rest()

	notice := findIn(t, k.tt, "Short notice")
	card := findIn(t, k.tt, "Context card")
	queued := findIn(t, k.tt, "Queued")
	stop := findIn(t, k.tt, "Stop")
	if !(notice.Y < card.Y && card.Y < queued.Y && queued.Y < stop.Y) {
		t.Fatalf("dock order violates spec (notice < card < queue < composer): notice=%v card=%v queued=%v stop=%v",
			notice.Y, card.Y, queued.Y, stop.Y)
	}
}

func TestShowProblemVisibleInSettings(t *testing.T) {
	r := newRig(t)
	r.app.ToggleSettings()
	settle(r.tt)
	r.app.ShowProblem("Could not open models.json: permission denied")
	settle(r.tt)
	if !r.shows("Could not open models.json: permission denied") {
		t.Fatalf("ShowProblem not visible while Settings is open: %q", r.tt.Texts())
	}
	if err := r.tt.Click("Dismiss"); err != nil {
		t.Fatalf("click Dismiss in Settings: %v", err)
	}
	settle(r.tt)
	if r.app.windowProblem.Peek() != "" {
		t.Fatalf("problem stayed set after Dismiss in Settings: %q", r.app.windowProblem.Peek())
	}
}

func TestNarrowIdleComposerHidesEffortButton(t *testing.T) {
	r := newRig(t)
	r.app.room.zoomTo(2)
	r.tt.Resize(minWidth, minHeight)
	settle(r.tt)

	// At 200% zoom and 640px wide, logical width is 320pt with dock padding leaving
	// composer width <= hideEffortIdleAt (280pt), so effort hides cleanly.
	if r.shows("Medium") || r.shows("High") || r.shows("Low") {
		t.Fatalf("expected effort selector hidden in narrow idle composer, saw %q", r.tt.Texts())
	}
	send := findIn(t, r.tt, "Send")
	if send.X+send.W > float32(minWidth) {
		t.Fatalf("Send button overflowed narrow window: %+v", send)
	}
}

func TestShowProblemSurfacesDismissibleBanner(t *testing.T) {
	r := newRig(t)
	r.app.ShowProblem("Could not open env: permission denied")
	settle(r.tt)
	if !r.shows("Could not open env: permission denied") {
		t.Fatalf("expected ShowProblem banner, saw %q", r.tt.Texts())
	}
	if err := r.tt.Click("Dismiss"); err != nil {
		t.Fatalf("click Dismiss: %v", err)
	}
	settle(r.tt)
	if r.app.windowProblem.Peek() != "" {
		t.Fatalf("problem banner still set after Dismiss: %q", r.app.windowProblem.Peek())
	}
}

func TestStopButtonShowsReactiveStoppingFeedback(t *testing.T) {
	k := newQueue(t)
	k.rest()

	if k.shows("Stopping") {
		t.Fatal("Stopping shown before Stop was pressed")
	}
	k.clickNamed("Stop")
	k.rest()

	if !k.shows("Stopping") {
		t.Fatalf("expected Stopping status after Stop click, saw %q", k.tt.Texts())
	}
	cv := k.app.convs.currentPeek()
	if got := cv.stopAsked.Peek(); got == "" {
		t.Fatal("stopAsked was not recorded")
	}
	k.until("first abort reached daemon", func() bool { return k.daemon.count(func() int { return k.daemon.aborts }) == 1 })
	// Clicking Stop a second time while stopping does not send a duplicate Abort.
	k.clickNamed("Stop")
	k.rest()
	if n := k.daemon.count(func() int { return k.daemon.aborts }); n != 1 {
		t.Fatalf("aborts = %d, want 1", n)
	}

	// On an Abort failure, stopAsked resets so Stop becomes usable again.
	cv.stopAsked.Set("")
	k.daemon.mu.Lock()
	k.daemon.abortErr = fmt.Errorf("temporary abort error")
	k.daemon.mu.Unlock()
	k.clickNamed("Stop")
	k.until("abort failure clears stopAsked", func() bool { return cv.stopAsked.Peek() == models.RunID("") && cv.problem.Peek() != "" })
	if k.shows("Stopping") {
		t.Fatal("Stopping stayed visible after abort failed")
	}
}

type blockingAbortDaemon struct {
	*fakeDaemon
	gate chan error
}

func (b *blockingAbortDaemon) Abort(ctx context.Context, _ string) error {
	select {
	case err := <-b.gate:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func TestStaleAbortFailureDoesNotClearNextRunStopAsked(t *testing.T) {
	k := newQueue(t)
	gate := make(chan error, 1)
	k.app.daemon.backend = &blockingAbortDaemon{fakeDaemon: k.daemon, gate: gate}
	k.rest()

	cv := k.app.convs.currentPeek()
	k.clickNamed("Stop")
	k.rest()
	if cv.stopAsked.Peek() == "" {
		t.Fatal("expected stopAsked set for run 1")
	}
	// Simulate a second Run already having stopAsked recorded before run 1's Abort fails.
	cv.stopAsked.Set("run-2")
	gate <- fmt.Errorf("stale abort error")
	k.until("stale abort error surfaced", func() bool { return cv.problem.Peek() != "" })
	if got := cv.stopAsked.Peek(); got != "run-2" {
		t.Fatalf("stale abort error overwrote stopAsked: got %q, want run-2", got)
	}
}
