package core

import (
	"context"
	"errors"
	"io"
	"reflect"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/models"
)

func delta(number uint64, text string) Event {
	return TextDelta{Time: time.Now(), SessionID: "s", Number: number, Text: text}
}

func numbers(t *testing.T, sub Subscription, count int) []uint64 {
	t.Helper()
	var out []uint64
	for range count {
		out = append(out, next(t, sub).Head().Number)
	}
	return out
}

// Publish never waits for a subscriber that does not read.
func TestPublishNeverBlocks(t *testing.T) {
	t.Parallel()
	feed := newFeed(nil)
	sub, err := feed.Subscribe(context.Background(), SubscribeBuffer(4))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sub.Close() }()
	done := make(chan struct{})
	go func() {
		defer close(done)
		for n := uint64(1); n <= 2000; n++ {
			feed.publish(storedEvent(n))
			feed.publish(delta(n, "x"))
		}
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Publish waited for a subscriber that does not read")
	}
}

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

// The Instance's stream has no number: a slow subscriber skips Events and is
// told how many.
func TestInstanceFeedSaysHowManyWereSkipped(t *testing.T) {
	t.Parallel()
	feed := newInstanceFeed()
	sub, err := feed.Subscribe(context.Background(), SubscribeBuffer(2))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sub.Close() }()
	for range 10 {
		feed.publish(storedEvent(0))
	}
	var skipped uint64
	seen := 0
	for seen+int(skipped) < 10 {
		event := next(t, sub)
		if gap, ok := event.(EventsSkipped); ok {
			skipped += gap.Skipped
			continue
		}
		seen++
	}
	if skipped == 0 || seen+int(skipped) != 10 {
		t.Fatalf("seen %d, skipped %d", seen, skipped)
	}
}

// A Run's stream carries one Run, from its RunStarted to its RunEnded, and ends.
func TestRunStreamEndsWithTheRun(t *testing.T) {
	t.Parallel()
	feed := newFeed(nil)
	sub, err := feed.Subscribe(context.Background(), SubscribeNextRun()...)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sub.Close() }()
	feed.publish(TurnStarted{Number: 1}) // before the Run: not in its stream
	feed.publish(RunStarted{Number: 2, RunID: "r1"})
	feed.publish(TurnStarted{Number: 3, RunID: "r1"})
	feed.publish(TurnStarted{Number: 4, RunID: "other"})
	feed.publish(RunEnded{Number: 5, RunID: "r1"})
	feed.publish(RunStarted{Number: 6, RunID: "r2"})
	if got := numbers(t, sub, 3); !reflect.DeepEqual(got, []uint64{2, 3, 5}) {
		t.Fatalf("the Run's stream = %v, want 2 3 5", got)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := sub.Next(ctx); !errors.Is(err, io.EOF) {
		t.Fatalf("after RunEnded, Next = %v, want io.EOF", err)
	}
}

// End lets a subscriber read what is queued, and then ends the stream.
func TestEndDrainsTheQueue(t *testing.T) {
	t.Parallel()
	feed := newFeed(nil)
	sub, err := feed.Subscribe(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for n := uint64(1); n <= 3; n++ {
		feed.publish(storedEvent(n))
	}
	sub.End()
	if got := numbers(t, sub, 3); !reflect.DeepEqual(got, []uint64{1, 2, 3}) {
		t.Fatalf("drained = %v", got)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := sub.Next(ctx); !errors.Is(err, io.EOF) {
		t.Fatalf("Next after End = %v, want io.EOF", err)
	}
}

// A subscriber needs Events its source cannot give: the stream ends with an
// error instead of waiting for ever.
func TestMissingEventsEndTheStream(t *testing.T) {
	t.Parallel()
	feed := newFeed(&sliceSource{})
	feed.publish(storedEvent(1))
	feed.publish(storedEvent(2))
	sub, err := feed.Subscribe(context.Background(), SubscribeAfter(0))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sub.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := sub.Next(ctx); !errors.Is(err, ErrEventsLost) {
		t.Fatalf("Next = %v, want ErrEventsLost", err)
	}
}

func TestSubscribeDoesNotLeakGoroutines(t *testing.T) {
	t.Parallel()
	model := &testModel{scripts: [][]models.ModelEvent{{{Kind: models.ModelEventKindDone, StopReason: models.StopReasonEndTurn}}}}
	agent, err := NewSession(context.Background(), WithModel(model))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = agent.Close(context.Background()) }()
	runtime.GC()
	before := runtime.NumGoroutine()
	for range 500 {
		ctx, cancel := context.WithCancel(context.Background())
		stream, err := agent.Subscribe(ctx)
		if err != nil {
			t.Fatal(err)
		}
		_ = stream.Close()
		cancel()
	}
	// Close removes every subscription deterministically; this cannot depend on
	// goroutine scheduling.
	agent.events.feed.mu.Lock()
	remaining := len(agent.events.feed.subs)
	agent.events.feed.mu.Unlock()
	if remaining != 0 {
		t.Fatalf("the Feed retained %d subscriptions after Close", remaining)
	}
	// The per-subscription waiter goroutines must exit too. Poll to the exact
	// baseline (no slack) so a real leak fails, tolerating transient runtime
	// goroutines until the deadline.
	deadline := time.Now().Add(5 * time.Second)
	for {
		runtime.GC()
		if runtime.NumGoroutine() <= before {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("goroutines before=%d after=%d", before, runtime.NumGoroutine())
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// Next returns the context's error, not io.EOF, when the context given to
// Subscribe is canceled.
func TestCanceledSubscribeContextEndsWithItsError(t *testing.T) {
	t.Parallel()
	feed := newFeed(nil)
	ctx, cancel := context.WithCancel(context.Background())
	sub, err := feed.Subscribe(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sub.Close() }()
	cancel()
	_, err = sub.Next(context.Background())
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Next = %v, want context.Canceled", err)
	}
}

// Close is still a clean end.
func TestCloseStillEndsWithEOF(t *testing.T) {
	t.Parallel()
	feed := newFeed(nil)
	sub, err := feed.Subscribe(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	_ = sub.Close()
	if _, err := sub.Next(context.Background()); !errors.Is(err, io.EOF) {
		t.Fatalf("Next = %v, want io.EOF", err)
	}
}

// A full queue of deltas drops the oldest one to make room, and then takes the
// new one: one delta is lost, not two.
func TestFullQueueDropsOneDeltaAndKeepsTheNewOne(t *testing.T) {
	t.Parallel()
	feed := newFeed(nil)
	s := &subscription{feed: feed, max: 2, wake: make(chan struct{}, 1)}
	s.queue = []Event{delta(0, "a"), delta(0, "b")}
	s.offer(delta(0, "c"), "")
	var got []string
	for _, e := range s.queue {
		got = append(got, e.(TextDelta).Text)
	}
	if len(got) != 2 || got[0] != "b" || got[1] != "c" {
		t.Fatalf("queue = %v, want [b c]", got)
	}
}

// A mixed Feed counts one skipped Event when one delta is dropped for another.
func TestMixedFeedCountsOneSkippedDelta(t *testing.T) {
	t.Parallel()
	feed := newInstanceFeed()
	s := &subscription{feed: feed, max: 2, wake: make(chan struct{}, 1)}
	s.queue = []Event{delta(0, "a"), delta(0, "b")}
	s.offer(delta(0, "c"), "")
	if s.skipped != 1 || len(s.queue) != 2 {
		t.Fatalf("skipped = %d, queue = %d, want 1 and 2", s.skipped, len(s.queue))
	}
}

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

// live waits until a subscription has caught up and takes live Events.
func live(t *testing.T, sub Subscription) {
	t.Helper()
	s, ok := sub.(*subscription)
	if !ok {
		t.Fatalf("Subscription = %T, want *subscription", sub)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		s.mu.Lock()
		behind := s.behind
		s.mu.Unlock()
		if !behind {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("the subscription never went live")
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

// A Feed without a source drops the Events it trims from memory, not only from
// its slice.
func TestRetainZeroesTheTrimmedTail(t *testing.T) {
	t.Parallel()
	feed := newFeed(nil)
	feed.ringCap = 4
	for n := uint64(1); n <= 5; n++ {
		feed.publish(storedEvent(n))
	}
	feed.mu.Lock()
	defer feed.mu.Unlock()
	full := feed.ring[:cap(feed.ring)]
	for i := len(feed.ring); i < len(full); i++ {
		if full[i] != nil {
			t.Fatalf("ring[%d] still holds an Event past len %d", i, len(feed.ring))
		}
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

// publishReturns reports whether publish returns within a second.
func publishReturns(publish func()) bool {
	done := make(chan struct{})
	go func() { publish(); close(done) }()
	select {
	case <-done:
		return true
	case <-time.After(time.Second):
		return false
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
	s, err := feed.Subscribe(context.Background(), SubscribeTail(10*time.Millisecond), SubscribeFilter(func(e Event) bool {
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
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			var failure error
			for failure == nil {
				_, failure = bad.Next(ctx)
			}
			var runtimeErr *models.RuntimeError
			if !errors.As(failure, &runtimeErr) || runtimeErr.Code != models.CodeExtensionFailure {
				t.Fatalf("Next error = %v, want an extension_failure RuntimeError", failure)
			}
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
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, err = s.Next(ctx)
	var runtimeErr *models.RuntimeError
	if !errors.As(err, &runtimeErr) || runtimeErr.Code != models.CodeExtensionFailure {
		t.Fatalf("Next error = %v, want an extension_failure RuntimeError", err)
	}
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
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Prompt hung after a filter panicked")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, err = sub.Next(ctx)
	var runtimeErr *models.RuntimeError
	if !errors.As(err, &runtimeErr) || runtimeErr.Code != models.CodeExtensionFailure {
		t.Fatalf("Next error = %v, want an extension_failure RuntimeError", err)
	}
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
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, err = s.Next(ctx)
	var runtimeErr *models.RuntimeError
	if !errors.As(err, &runtimeErr) || runtimeErr.Code != models.CodeExtensionFailure {
		t.Fatalf("Next error = %v, want an extension_failure RuntimeError", err)
	}
}
