package core

import (
	"context"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/models"
)

// A subscriber that falls behind stops being buffered and catches up by number:
// it sees every stored Event once, in order. Only deltas are skipped.
func TestSlowSubscriberCatchesUpFromTheRecord(t *testing.T) {
	t.Parallel()
	feed := newFeed(nil)
	sub, err := feed.Subscribe(context.Background(), SubscribeBuffer(4))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sub.Close() }()
	const total = 500
	for n := uint64(1); n <= total; n++ {
		feed.publish(storedEvent(n))
		feed.publish(delta(n, "x"))
	}
	var stored []uint64
	deadline := time.After(10 * time.Second)
	for len(stored) < total {
		select {
		case <-deadline:
			t.Fatalf("saw %d of %d stored Events", len(stored), total)
		default:
		}
		event := next(t, sub)
		if event.Class() == EventClassStored {
			stored = append(stored, event.Head().Number)
		}
	}
	for i, number := range stored {
		if number != uint64(i+1) {
			t.Fatalf("stored Event %d has number %d: a gap or a duplicate", i, number)
		}
	}
}

// A Session's stream starts after any number: first the Events the source
// keeps, then the live ones, without a gap or a duplicate.
func TestSubscribeAfterReadsTheRecordThenGoesLive(t *testing.T) {
	t.Parallel()
	feed := newFeed(nil)
	for n := uint64(1); n <= 5; n++ {
		feed.publish(storedEvent(n))
	}
	sub, err := feed.Subscribe(context.Background(), SubscribeAfter(2))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sub.Close() }()
	if got := numbers(t, sub, 3); !reflect.DeepEqual(got, []uint64{3, 4, 5}) {
		t.Fatalf("catch-up = %v, want 3 4 5", got)
	}
	// Event 6 is read before it is published again. A stream that is still
	// catching up reads what it missed from what the Feed retains, and a Feed
	// with no source retains whatever is published to it, so a duplicate that
	// came before the stream had Event 6 would be read from there as well.
	feed.publish(storedEvent(6))
	if got := numbers(t, sub, 1); !reflect.DeepEqual(got, []uint64{6}) {
		t.Fatalf("live = %v, want 6", got)
	}
	feed.publish(storedEvent(6)) // a duplicate is ignored
	feed.publish(storedEvent(7))
	if got := numbers(t, sub, 1); !reflect.DeepEqual(got, []uint64{7}) {
		t.Fatalf("after the duplicate = %v, want 7", got)
	}
}

type sliceSource struct {
	mu     sync.Mutex
	events []Event
}

func (s *sliceSource) add(event Event) {
	s.mu.Lock()
	s.events = append(s.events, event)
	s.mu.Unlock()
}

func (s *sliceSource) EventsAfter(_ context.Context, after uint64, _ int) ([]Event, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Event
	for _, event := range s.events {
		if event.Head().Number > after {
			out = append(out, event)
		}
	}
	return out, nil
}

// Catch-up reads from the Feed's source, when it has one.
func TestCatchUpReadsFromTheSource(t *testing.T) {
	t.Parallel()
	source := &sliceSource{}
	feed := newFeed(source)
	for n := uint64(1); n <= 50; n++ {
		source.add(storedEvent(n)) // written first, then sent
		feed.publish(storedEvent(n))
	}
	sub, err := feed.Subscribe(context.Background(), SubscribeAfter(10))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sub.Close() }()
	got := numbers(t, sub, 40)
	if got[0] != 11 || got[39] != 50 {
		t.Fatalf("catch-up from the source = %v", got)
	}
}

// live waits until a subscription has caught up and takes live Events.
func live(t *testing.T, sub Subscription) {
	t.Helper()
	s, ok := sub.(*subscription)
	if !ok {
		t.Fatalf("Subscription = %T, want *subscription", sub)
	}
	eventually(t, "the subscription to go live", func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		return !s.behind
	})
}

// A number that is not the next one means an Event was written that the Feed
// was not given. The subscriber reads it, and what follows, from the source,
// and sees each stored Event once, in order.
func TestAGapInTheNumbersIsReadFromTheSource(t *testing.T) {
	t.Parallel()
	source := &sliceSource{}
	feed := newFeed(source)
	for n := uint64(1); n <= 2; n++ {
		source.add(storedEvent(n))
		feed.publish(storedEvent(n))
	}
	sub, err := feed.Subscribe(context.Background(), SubscribeAfter(2))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sub.Close() }()
	live(t, sub)
	for n := uint64(3); n <= 6; n++ {
		source.add(storedEvent(n)) // written, by this Instance or another
	}
	feed.publish(storedEvent(5)) // 3 and 4 were written elsewhere
	feed.publish(storedEvent(6))
	if got := numbers(t, sub, 4); !reflect.DeepEqual(got, []uint64{3, 4, 5, 6}) {
		t.Fatalf("stream = %v, want 3 4 5 6", got)
	}
}

// blockingSource holds EventsAfter until released, and says when it is called.
type blockingSource struct {
	sliceSource

	entered chan struct{}
	release chan struct{}
	armed   atomic.Bool
}

func (b *blockingSource) EventsAfter(ctx context.Context, after uint64, limit int) ([]Event, error) {
	if b.armed.Load() {
		select {
		case b.entered <- struct{}{}:
			<-b.release
		default:
		}
	}
	return b.sliceSource.EventsAfter(ctx, after, limit)
}

// The tail looks in the source while the stream is live, and a delta published
// during the look is not lost: the look is not a catch-up.
func TestTailDoesNotDropDeltasWhileItReads(t *testing.T) {
	t.Parallel()
	source := &blockingSource{entered: make(chan struct{}, 1), release: make(chan struct{})}
	feed := newFeed(source)
	source.add(storedEvent(1))
	feed.publish(storedEvent(1))
	sub, err := feed.Subscribe(context.Background(), SubscribeAfter(1), SubscribeTail(5*time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sub.Close() }()
	live(t, sub)
	source.armed.Store(true)
	select {
	case <-source.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("the tail never looked in the source")
	}
	feed.publish(TextDelta{Number: 1, Text: "hello"})
	close(source.release)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	event, err := sub.Next(ctx)
	if err != nil {
		t.Fatalf("the delta published during the look was lost: %v", err)
	}
	if _, ok := event.(TextDelta); !ok {
		t.Fatalf("got %s, want the delta", event.Kind())
	}
}

// A Session's stream that follows a Record another Instance writes gets no
// Events from its own Feed. SubscribeTail has it look in the source now and
// then, so the stored Events that the other Instance wrote still arrive, in
// order, once each.
func TestTailReadsEventsThatThisFeedWasNeverGiven(t *testing.T) {
	t.Parallel()
	source := &sliceSource{}
	feed := newFeed(source)
	for n := uint64(1); n <= 2; n++ {
		source.add(storedEvent(n))
	}
	sub, err := feed.Subscribe(context.Background(), SubscribeAfter(0), SubscribeTail(5*time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sub.Close() }()
	if got := numbers(t, sub, 2); !reflect.DeepEqual(got, []uint64{1, 2}) {
		t.Fatalf("stream = %v, want 1 2", got)
	}
	live(t, sub)

	// Written elsewhere: nothing is published here.
	source.add(storedEvent(3))
	source.add(storedEvent(4))
	if got := numbers(t, sub, 2); !reflect.DeepEqual(got, []uint64{3, 4}) {
		t.Fatalf("stream = %v, want 3 4", got)
	}

	// This Instance becomes the writer: its own publishes join the stream
	// without a repeat.
	source.add(storedEvent(5))
	feed.publish(storedEvent(5))
	source.add(storedEvent(6))
	feed.publish(storedEvent(6))
	if got := numbers(t, sub, 2); !reflect.DeepEqual(got, []uint64{5, 6}) {
		t.Fatalf("stream = %v, want 5 6", got)
	}
}

// Without SubscribeTail a stream reads only what its Feed is given.
func TestWithoutTailAnIdleStreamStaysIdle(t *testing.T) {
	t.Parallel()
	source := &sliceSource{}
	feed := newFeed(source)
	sub, err := feed.Subscribe(context.Background(), SubscribeAfter(0))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sub.Close() }()
	live(t, sub)
	source.add(storedEvent(1))
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if event, err := sub.Next(ctx); err == nil {
		t.Fatalf("an idle stream delivered %v without being given it", event.Kind())
	}
}

// A stream that names no Event to look on from would find nothing that another
// Instance writes, so the tail is refused without one.
func TestATailNeedsAPlaceToStart(t *testing.T) {
	t.Parallel()
	feed := newFeed(&sliceSource{})
	if sub, err := feed.Subscribe(context.Background(), SubscribeTail(time.Millisecond)); !models.IsCode(err, models.CodeInvalidArgument) || sub != nil {
		t.Fatalf("Subscribe = %v, %v, want invalid_argument", sub, err)
	}
}
