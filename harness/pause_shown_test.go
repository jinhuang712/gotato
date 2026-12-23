package harness

import (
	"testing"
	"time"

	"github.com/jinhuang712/gotato/internal/testkit"
)

// The Clients are told when one Session stops pausing as another starts to, though
// as many are pausing as before.
func TestWatchPausingTellsWhichSessionsArePausing(t *testing.T) {
	t.Parallel()
	h := newPauseRig(t).h
	for _, id := range []string{"a", "b"} {
		if err := h.reserve(id); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { h.unreserve(id) })
	}
	name := personHold("a")
	if _, err := h.openHold(name, "a", ""); err != nil {
		t.Fatal(err)
	}
	holds := func(ids ...string) {
		h.pauses.mu.Lock()
		defer h.pauses.mu.Unlock()
		held := map[string]bool{}
		for _, id := range ids {
			held[id] = true
		}
		h.pauses.holds[name].held = held
	}
	client, ok := h.hub.join()
	if !ok {
		t.Fatal("the hub is closed")
	}
	defer h.hub.leave(client)
	told := func(what string) {
		t.Helper()
		select {
		case <-client.wake:
			_, _ = client.drain()
		case <-time.After(testkit.HangLimit):
			t.Fatalf("no notice of %s", what)
		}
	}
	holds("a")
	watched := make(chan struct{})
	go func() { defer close(watched); h.watchPausing() }()
	told("the first look")
	holds("b")
	told("b in the place of a")
	holds()
	told("the last")
	<-watched
}
