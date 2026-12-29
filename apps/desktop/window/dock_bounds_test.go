package window

import (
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
