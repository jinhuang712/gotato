package core

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/models"
)

// A filter with plain captured state is never called by two goroutines at
// once: the publisher's and the subscriber's catch-up. Run with -race.
func TestSubscribeFilterIsNotCalledConcurrently(t *testing.T) {
	t.Parallel()
	source := &sliceSource{}
	feed := newFeed(source)
	calls := 0 // unsynchronized on purpose
	sub, err := feed.Subscribe(context.Background(),
		SubscribeAfter(0), SubscribeBuffer(1),
		SubscribeFilter(func(Event) bool { calls++; return true }))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sub.Close() }()
	const total = 300
	for n := uint64(1); n <= total; n++ {
		source.add(storedEvent(n))
	}
	var wg sync.WaitGroup
	wg.Go(func() {
		for n := uint64(1); n <= total; n++ {
			feed.publish(storedEvent(n))
		}
	})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for range total {
		if _, err := sub.Next(ctx); err != nil {
			t.Fatal(err)
		}
	}
	wg.Wait()
}

func TestSubscribeNoDeltasSkipsTheFilterForStreamingEvents(t *testing.T) {
	t.Parallel()
	feed := newInstanceFeed()
	var seen []EventClass
	sub, err := feed.Subscribe(t.Context(), SubscribeBuffer(1), SubscribeNoDeltas(),
		SubscribeFilter(func(e Event) bool {
			seen = append(seen, e.Class())
			return true
		}))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sub.Close() }()
	for _, e := range []Event{TextDelta{}, ReasoningDelta{}, ToolCallOpened{}, ToolProgress{}, storedEvent(1)} {
		feed.publish(e)
	}
	if !reflect.DeepEqual(seen, []EventClass{EventClassStored}) {
		t.Fatalf("filter saw %v, want only the stored event", seen)
	}
	if e, err := sub.Next(t.Context()); err != nil || e.Head().Number != 1 {
		t.Fatalf("next event = %v, %v, want stored event 1", e, err)
	}
}

// A filter may close its own Subscription: it runs outside the Feed's lock.
func TestFilterMayCloseItsSubscription(t *testing.T) {
	t.Parallel()
	feed := newFeed(nil)
	var sub Subscription
	ready := make(chan struct{})
	s, err := feed.Subscribe(context.Background(), SubscribeFilter(func(e Event) bool {
		<-ready
		if e.Head().Number == 2 {
			_ = sub.Close()
		}
		return true
	}))
	if err != nil {
		t.Fatal(err)
	}
	sub = s
	close(ready)
	if !publishReturns(func() { feed.publish(storedEvent(1)); feed.publish(storedEvent(2)) }) {
		t.Fatal("Publish did not return after a filter closed its Subscription")
	}
}

// A filter on an Instance's Feed that closes its Subscription does not stall
// the Session Feeds that mirror to it.
func TestInstanceFilterMayCloseItsSubscription(t *testing.T) {
	t.Parallel()
	inst := newInstanceFeed()
	first, second := newFeed(nil), newFeed(nil)
	first.mirrorTo(inst)
	second.mirrorTo(inst)
	var sub Subscription
	ready := make(chan struct{})
	s, err := inst.Subscribe(context.Background(), SubscribeFilter(func(Event) bool {
		<-ready
		_ = sub.Close()
		return true
	}))
	if err != nil {
		t.Fatal(err)
	}
	sub = s
	close(ready)
	if !publishReturns(func() { first.publish(storedEvent(1)) }) {
		t.Fatal("Publish did not return")
	}
	if !publishReturns(func() { second.publish(storedEvent(1)) }) {
		t.Fatal("another Session's Publish stalled")
	}
}

// A filter that calls End while the subscriber reads the source does not lock
// the subscription up.
func TestFilterMayEndWhileTheTailReads(t *testing.T) {
	t.Parallel()
	source := &sliceSource{}
	feed := newFeed(source)
	var sub Subscription
	ready := make(chan struct{})
	s, err := feed.Subscribe(context.Background(), SubscribeAfter(0), SubscribeTail(10*time.Millisecond), SubscribeFilter(func(e Event) bool {
		<-ready
		if e.Head().Number == 2 {
			sub.End()
		}
		return true
	}))
	if err != nil {
		t.Fatal(err)
	}
	sub = s
	close(ready)
	source.add(storedEvent(1))
	feed.publish(storedEvent(1))
	next(t, s)
	source.add(storedEvent(2)) // written by another Instance: only the tail sees it
	time.Sleep(100 * time.Millisecond)
	if !publishReturns(func() { feed.publish(storedEvent(3)) }) {
		t.Fatal("Publish blocked after a filter called End")
	}
}

// endsInAnExtensionFailure reads a Subscription to its end, which a panic in
// host code brought.
func endsInAnExtensionFailure(t *testing.T, s Subscription) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var err error
	for err == nil {
		_, err = s.Next(ctx)
	}
	if failure, ok := errors.AsType[*models.RuntimeError](err); !ok || failure.Code != models.CodeExtensionFailure {
		t.Fatalf("Next error = %v, want an extension_failure RuntimeError", err)
	}
}

// A panic in a filter, a label filter or an until function ends that
// Subscription with an extension failure; the publisher goes on.
func TestHostFunctionPanicEndsOnlyThatSubscription(t *testing.T) {
	t.Parallel()
	boom := func(Event) bool { panic("boom") }
	for name, options := range map[string][]SubscribeOption{
		"filter":  {SubscribeFilter(boom)},
		"labeled": {subscribeLabelFilter(func(Event, string) bool { panic("boom") })},
		"until":   {SubscribeUntil(boom)},
	} {
		t.Run(name, func(t *testing.T) {
			feed := newFeed(nil)
			bad, err := feed.Subscribe(context.Background(), options...)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = bad.Close() }()
			good, err := feed.Subscribe(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = good.Close() }()
			if !publishReturns(func() { feed.publish(storedEvent(1)); feed.publish(storedEvent(2)) }) {
				t.Fatal("Publish did not return")
			}
			endsInAnExtensionFailure(t, bad)
			if got := numbers(t, good, 2); !reflect.DeepEqual(got, []uint64{1, 2}) {
				t.Fatalf("the other Subscription got %v", got)
			}
		})
	}
}

// A panic in the source's EventsAfter ends the Subscription with an error.
type panicSource struct{}

func (panicSource) EventsAfter(context.Context, uint64, int) ([]Event, error) { panic("boom") }

func TestEventSourcePanicEndsTheSubscription(t *testing.T) {
	t.Parallel()
	feed := newFeed(panicSource{})
	s, err := feed.Subscribe(context.Background(), SubscribeAfter(0))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	endsInAnExtensionFailure(t, s)
}

// A filter that panics while a Session runs fails nothing: the Run ends, and
// the Subscription reports it.
func TestFilterPanicDoesNotHangTheSession(t *testing.T) {
	t.Parallel()
	s, err := NewSession(context.Background(), WithModel(&testModel{scripts: [][]models.ModelEvent{{{Kind: models.ModelEventKindDone, StopReason: models.StopReasonEndTurn}}}}))
	if err != nil {
		t.Fatal(err)
	}
	sub, err := s.Subscribe(context.Background(), SubscribeFilter(func(Event) bool { panic("boom") }))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sub.Close() }()
	done := make(chan error, 1)
	go func() { _, err := s.Prompt(context.Background(), models.UserMessage("hi")); done <- err }()
	if err := awaitValue(t, "Prompt to return after a filter panicked", done); err != nil {
		t.Fatal(err)
	}
	endsInAnExtensionFailure(t, sub)
}

// A panic in a subscribeVerify function ends the Subscription with an error.
func TestVerifyPanicEndsTheSubscription(t *testing.T) {
	t.Parallel()
	source := &sliceSource{}
	source.add(storedEvent(1))
	feed := newFeed(source)
	s, err := feed.Subscribe(context.Background(), SubscribeAfter(0), subscribeVerify(func(context.Context) error { panic("boom") }))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	endsInAnExtensionFailure(t, s)
}
