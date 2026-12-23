package core

import (
	"context"
	"errors"
	"io"
	"reflect"
	"runtime"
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
	s := &subscription{feed: feed, buffer: 2, wake: make(chan struct{}, 1)}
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
	s := &subscription{feed: feed, buffer: 2, wake: make(chan struct{}, 1)}
	s.queue = []Event{delta(0, "a"), delta(0, "b")}
	s.offer(delta(0, "c"), "")
	if s.skipped != 1 || len(s.queue) != 2 {
		t.Fatalf("skipped = %d, queue = %d, want 1 and 2", s.skipped, len(s.queue))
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

// The Session's Events are read through a subscription, never through an
// Extension: a Run's Events come in production order, and the Record numbers
// them without a gap.
func TestSubscriberSeesProductionOrder(t *testing.T) {
	t.Parallel()
	model := &recordingModel{scripts: [][]models.ModelEvent{finalScript("done")}}
	agent, err := NewSession(context.Background(), WithModel(model))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = agent.Close(context.Background()) }()
	seen := recordAll(t, agent)
	if _, err := agent.Prompt(context.Background(), models.UserMessage("hello")); err != nil {
		t.Fatal(err)
	}
	kinds := seen.kinds()
	if len(kinds) == 0 || kinds[0] != EventKindRunStarted || kinds[len(kinds)-1] != EventKindRunEnded {
		t.Fatalf("observed order = %v", kinds)
	}
	var last uint64
	for _, event := range seen.events() {
		if event.Class() != EventClassStored {
			continue
		}
		if event.Head().Number != last+1 {
			t.Fatalf("stored Event numbers have a gap: %d after %d (%v)", event.Head().Number, last, kinds)
		}
		last = event.Head().Number
	}
}

// Events are values: what one subscriber does to its copy of an Event is not
// seen by another subscriber of the same Session.
func TestSubscriberEditsOfItsEventCopyAreIsolated(t *testing.T) {
	t.Parallel()
	model := &recordingModel{scripts: [][]models.ModelEvent{finalScript("done")}}
	agent, err := NewSession(context.Background(), WithModel(model))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = agent.Close(context.Background()) }()
	first := recordAll(t, agent)
	second := recordAll(t, agent)
	if _, err := agent.Prompt(context.Background(), models.UserMessage("hello")); err != nil {
		t.Fatal(err)
	}
	for _, event := range first.events() {
		if ended, ok := event.(TurnEnded); ok {
			ended.ElapsedMS = -1
			ended.TextBytes = 12345
		}
	}
	found := false
	for _, event := range second.events() {
		if ended, ok := event.(TurnEnded); ok {
			found = true
			if ended.ElapsedMS == -1 || ended.TextBytes == 12345 {
				t.Fatal("one subscriber's edit leaked into another's Event")
			}
		}
	}
	if !found {
		t.Fatal("no TurnEnded Event")
	}
}
