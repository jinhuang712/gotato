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
