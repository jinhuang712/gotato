package record_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/internal/journaltest"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/runtime/store"
)

// Write returns the Events it wrote, numbered, and the ones the Record had
// queued before them come first.
func TestWriteReturnsQueuedEventsFirst(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := store.NewMemoryStore()
	writer, err := store.CreateWriter(ctx, st, record.New(record.WithID("w1")), "instance-a")
	if err != nil {
		t.Fatal(err)
	}
	writer.Record().Set("agent", "support")
	events, err := writer.Write(ctx, []core.Event{journaltest.MessageEvent(models.UserMessage("hi")), core.TurnStarted{Header: journaltest.Header()}})
	if err != nil {
		t.Fatal(err)
	}
	wantKinds := []core.EventKind{core.EventKindMetadataChanged, core.EventKindMessageCommitted, core.EventKindTurnStarted}
	if got := journaltest.KindsOf(events); len(got) != 3 || got[0] != wantKinds[0] || got[1] != wantKinds[1] || got[2] != wantKinds[2] {
		t.Fatalf("Write returned %v, want %v", got, wantKinds)
	}
	for i, event := range events {
		if event.Head().Number != uint64(3+i) || event.Head().SessionID != "w1" {
			t.Fatalf("event %d = %s numbered %d for %q, want number %d", i, event.Kind(), event.Head().Number, event.Head().SessionID, 3+i)
		}
	}
	if got := journaltest.StoredKinds(t, st, "w1", 2); len(got) != 3 || got[0] != wantKinds[0] || got[2] != wantKinds[2] {
		t.Fatalf("stored %v", got)
	}
}

func TestEventsAfterReadsStoredEventsByNumber(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := store.NewMemoryStore()
	writer, err := store.CreateWriter(ctx, st, record.New(record.WithID("e1")), "instance-a")
	if err != nil {
		t.Fatal(err)
	}
	journaltest.Commit(t, writer, models.UserMessage("one"))
	journaltest.Commit(t, writer, models.AssistantMessage("two"))
	all, err := writer.EventsAfter(ctx, 0, 0)
	if err != nil || len(all) != 4 {
		t.Fatalf("EventsAfter(0) = %v, %v", journaltest.KindsOf(all), err)
	}
	after, err := writer.EventsAfter(ctx, 2, 0)
	if err != nil || len(after) != 2 || after[0].Head().Number != 3 || after[1].Head().Number != 4 {
		t.Fatalf("EventsAfter(2) = %v, %v", journaltest.KindsOf(after), err)
	}
	if m, ok := after[0].(core.MessageCommitted); !ok || models.TextOf(m.Message) != "one" {
		t.Fatalf("event 3 = %+v", after[0])
	}
	if _, ok := after[1].(core.ReplyEnded); !ok {
		t.Fatalf("event 4 = %+v", after[1])
	}
	none, err := writer.EventsAfter(ctx, 4, 0)
	if err != nil || len(none) != 0 {
		t.Fatalf("EventsAfter(4) = %v, %v", journaltest.KindsOf(none), err)
	}
}

func turnStarted() core.Event { return core.TurnStarted{Header: journaltest.Header()} }

func TestEventLimitBoundsRetention(t *testing.T) {
	t.Parallel()
	s := record.New(record.WithEventLimit(3))
	for range 10 {
		if _, err := s.Write(context.Background(), []core.Event{turnStarted()}); err != nil {
			t.Fatal(err)
		}
	}
	events := s.Events()
	if len(events) != 3 || events[0].Head().Number != 8 || events[2].Head().Number != 10 {
		t.Fatalf("events = %+v, want numbers 8 to 10", events)
	}
}

func TestEventLimitZeroKeepsDefault(t *testing.T) {
	t.Parallel()
	s := record.New(record.WithEventLimit(0))
	if _, err := s.Write(context.Background(), []core.Event{turnStarted()}); err != nil {
		t.Fatal(err)
	}
	if len(s.Events()) != 1 {
		t.Fatalf("zero limit retained %d events, want 1", len(s.Events()))
	}
	disabled := record.New(record.WithEventLimit(-1))
	if _, err := disabled.Write(context.Background(), []core.Event{turnStarted()}); err != nil {
		t.Fatal(err)
	}
	if len(disabled.Events()) != 0 {
		t.Fatalf("negative limit retained %d events", len(disabled.Events()))
	}
}

// The Events a Record returns are a copy of its window: a caller that edits
// the slice does not change what the Record keeps.
func TestEventsReturnsACopyOfTheWindow(t *testing.T) {
	t.Parallel()
	s := record.New()
	if _, err := s.Write(context.Background(), []core.Event{turnStarted(), core.TurnEnded{Header: journaltest.Header()}}); err != nil {
		t.Fatal(err)
	}
	events := s.Events()
	events[0] = core.RunEnded{Header: journaltest.Header()}
	if kinds := journaltest.KindsOf(s.Events()); len(kinds) != 2 || kinds[0] != core.EventKindTurnStarted || kinds[1] != core.EventKindTurnEnded {
		t.Fatalf("a caller's edit reached the Record's window: %v", kinds)
	}
}

// Events keep their own typed fields: a RunEnded read back holds what was
// written, whatever the caller does to its own copy of the value afterwards.
func TestEventsKeepTheirFields(t *testing.T) {
	t.Parallel()
	s := record.New()
	ended := core.RunEnded{Header: core.NewHeader("", "run-1", 0), Status: core.RunStatusCompleted, Turns: 2, Usage: models.Usage{TotalTokens: 9}}
	if _, err := s.Write(context.Background(), []core.Event{ended}); err != nil {
		t.Fatal(err)
	}
	ended.Turns = 99
	got, ok := s.Events()[0].(core.RunEnded)
	if !ok || got.Turns != 2 || got.Usage.TotalTokens != 9 || got.RunID != "run-1" {
		t.Fatalf("event = %+v", s.Events()[0])
	}
}

func TestRingBufferKeepsNewestInOrder(t *testing.T) {
	t.Parallel()
	s := record.New(record.WithEventLimit(2))
	for i := range 5 {
		hd := journaltest.Header()
		hd.Turn = models.TurnNumber(i)
		if _, err := s.Write(context.Background(), []core.Event{core.TurnStarted{Header: hd}}); err != nil {
			t.Fatal(err)
		}
	}
	events := s.Events()
	if len(events) != 2 || events[0].Head().Number != 4 || events[1].Head().Number != 5 || events[0].Head().Turn != 3 || events[1].Head().Turn != 4 {
		t.Fatalf("events = %+v", events)
	}
}

// A Session over a Record that is not stored can read again only the Events its
// window holds. A stream that starts before the window says so, with
// ErrEventsLost, where it used to start at the window as if nothing was missing.
func TestStreamBeforeTheWindowOfAnUnstoredRecordIsLost(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r := record.New()
	s, err := core.NewSession(context.Background(), core.WithModel(testkit.EchoModel{}), core.WithTranscript(r))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close(ctx) }()
	for i := range 200 {
		if _, err := s.Prompt(ctx, models.UserMessage(fmt.Sprintf("p%d", i))); err != nil {
			t.Fatal(err)
		}
	}
	sub, err := s.Subscribe(ctx, core.SubscribeAfter(0))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sub.Close() }()
	read, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if event, err := sub.Next(read); !errors.Is(err, core.ErrEventsLost) {
		t.Fatalf("Subscribe(SubscribeAfter(0)) after the window = %v, %v; want ErrEventsLost", event, err)
	}
	// A stream that starts inside the window is fine.
	events := r.Events()
	from := events[len(events)/2].Head().Number
	inside, err := s.Subscribe(ctx, core.SubscribeAfter(from))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = inside.Close() }()
	if event, err := inside.Next(read); err != nil || event.Head().Number != from+1 {
		t.Fatalf("Subscribe(SubscribeAfter(%d)) = %v, %v; want %d", from, event, err, from+1)
	}
}
