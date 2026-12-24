package client

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"
)

// A stored Event of a kind that this Client does not know moves the position
// as any other: the Watch catches up with it, and goes on after it.
func TestWatchCountsAnEventOfAnUnknownKind(t *testing.T) {
	unknown := "id: 2\nevent: later_kind\ndata: {\"kind\":\"later_kind\",\"session_id\":\"s\",\"number\":2}\n\n"
	srv, c := newScript(t, streamHeld("e1", 2, sse(t, stored(1))+unknown), streamHeld("e1", 2, sse(t, stored(3))))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	log := &watchLog{cancel: cancel, stopAt: 3}
	w := log.watcher()
	w.State = nil
	w.CaughtUp = func() { log.add("caught up") }
	if err := c.Watch(ctx, "s", w); !errors.Is(err, context.Canceled) {
		t.Fatalf("Watch ended with %v", err)
	}
	want := []string{"run_started#1", "later_kind#2", "caught up", "caught up", "run_started#3"}
	if got := log.all(); !reflect.DeepEqual(got, want) {
		t.Errorf("got %v\nwant %v", got, want)
	}
	if q := srv.seen(); q[1] != "after=2&record_epoch=e1" {
		t.Errorf("the second connection asks %q, want to go on after 2", q[1])
	}
}

// A stream that opens and fails at once keeps the wait as long as it grew, and
// one that brought something new, or that held for longer than the wait, sets
// it back.
func TestWatchKeepsItsWaitUntilAStreamHolds(t *testing.T) {
	const grown = 8 * watchBackoffFirst
	failed := "event: error\ndata: {\"code\":\"store_failure\",\"message\":\"disk\"}\n\n"
	_, c := newScript(t, streamOK("e1", failed), streamOK("e1", sse(t, stored(1))+failed), streamOK("e1", ": keepalive\n\n"+failed))
	wt := &watch{client: c, session: "s"}
	for _, tc := range []struct {
		name         string
		before, want time.Duration
	}{
		{"fails at once", grown, grown},
		{"brings an Event", grown, watchBackoffFirst},
		{"holds longer than the wait", 0, watchBackoffFirst},
	} {
		wt.backoff, wt.resets = tc.before, 1
		if err := wt.attempt(t.Context()); !IsCode(err, "store_failure") {
			t.Fatalf("%s: attempt = %v", tc.name, err)
		}
		if wt.backoff != tc.want || (wt.resets == 0) != (tc.want == watchBackoffFirst) {
			t.Errorf("%s: the wait is %v after %d resets, want %v", tc.name, wt.backoff, wt.resets, tc.want)
		}
	}
}
