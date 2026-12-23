package store_test

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/journaltest"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

// Events reach the publisher in the order they were written, however many
// goroutines write: Flush publishes before it lets go of the lock that orders
// the writes.
func TestPublisherSeesEventsInWriteOrder(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := store.NewMemoryStore()
	var mu sync.Mutex
	var numbers []uint64
	writer, err := store.CreateWriter(ctx, st, record.New(record.WithID("order")), "instance-a", store.WithPublisher(func(e core.Event) {
		mu.Lock()
		numbers = append(numbers, e.Head().Number)
		mu.Unlock()
	}))
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	numbers = nil
	mu.Unlock()
	var wg sync.WaitGroup
	for g := range 8 {
		wg.Go(func() {
			for i := range 100 {
				writer.Record().Set("k", string(rune('a'+g))+string(rune('a'+i%26)))
				if err := writer.Flush(ctx); err != nil {
					t.Error(err)
					return
				}
			}
		})
	}
	wg.Wait()
	mu.Lock()
	defer mu.Unlock()
	for i := 1; i < len(numbers); i++ {
		if numbers[i] <= numbers[i-1] {
			t.Fatalf("published %d after %d", numbers[i], numbers[i-1])
		}
	}
	if len(numbers) == 0 {
		t.Fatal("nothing was published")
	}
}

// The publisher gets Events after their write has succeeded, in order: what
// Create, Flush and Release write, and what a live Session writes through
// Write, so it is the one sender of the Record's Events.
func TestPublisherReceivesWhatWasWrittenAfterTheWrite(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := store.NewMemoryStore()
	var published []core.Event
	publish := func(event core.Event) {
		// The Entry is in the store by now.
		entries, err := st.Log(ctx, "p1", 0, 0)
		if err != nil || uint64(len(entries)) < event.Head().Number {
			t.Errorf("%s numbered %d was published before its write: %d Entries stored, %v", event.Kind(), event.Head().Number, len(entries), err)
		}
		published = append(published, event)
	}
	writer, err := store.CreateWriter(ctx, st, record.New(record.WithID("p1")), "instance-a", store.WithPublisher(publish))
	if err != nil {
		t.Fatal(err)
	}
	if got := testkit.KindsOf(published); len(got) != 2 || got[0] != core.EventKindSessionCreated || got[1] != core.EventKindSessionClaimed {
		t.Fatalf("Create published %v", got)
	}
	writer.Record().Set("agent", "support")
	if err := writer.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	if got := testkit.KindsOf(published); len(got) != 3 || got[2] != core.EventKindMetadataChanged {
		t.Fatalf("Flush published %v", got)
	}
	// What a live Session writes through Write is returned to it, and sent by
	// the publisher before Write returns.
	events, err := writer.Write(ctx, []core.Event{journaltest.MessageEvent(models.UserMessage("hi"))})
	if err != nil || len(events) != 1 {
		t.Fatalf("Write = %v, %v", events, err)
	}
	if got := testkit.KindsOf(published); len(got) != 4 || got[3] != core.EventKindMessageCommitted {
		t.Fatalf("Write published %v", got)
	}
	if err := writer.Flush(ctx); err != nil || len(published) != 4 {
		t.Fatalf("a Flush with nothing queued published %v, %v", testkit.KindsOf(published), err)
	}
	for i, event := range published {
		if event.Head().Number != uint64(i+1) {
			t.Fatalf("published %d is %s numbered %d, want %d", i, event.Kind(), event.Head().Number, i+1)
		}
	}
}

// Release writes session_released, and hands it to the publisher after the
// write, with the number it holds in the Record. A Release with nothing to let
// go writes nothing.
func TestReleasePublishesSessionReleased(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := store.NewMemoryStore()
	if _, err := store.CreateWriter(ctx, st, record.New(record.WithID("rel")), "instance-a"); err != nil {
		t.Fatal(err)
	}
	var published []core.Event
	writer, err := store.OpenWriter(ctx, st, "rel", "instance-a", store.WithPublisher(func(e core.Event) { published = append(published, e) }))
	if err != nil {
		t.Fatal(err)
	}
	if got := testkit.KindsOf(published); len(got) != 1 || got[0] != core.EventKindSessionClaimed || published[0].Head().Number != 3 {
		t.Fatalf("OpenWriter published %v", got)
	}
	if err := writer.Release(ctx); err != nil {
		t.Fatal(err)
	}
	if got := testkit.KindsOf(published); len(got) != 2 || got[1] != core.EventKindSessionReleased || published[1].Head().Number != 4 {
		t.Fatalf("Release published %v", got)
	}
	released, ok := published[1].(core.SessionReleased)
	if !ok {
		t.Fatalf("published[1] = %T, want core.SessionReleased", published[1])
	}
	if released.Instance != "instance-a" || released.Epoch != 1 {
		t.Fatalf("session_released = %+v", released)
	}
	entries, err := st.Log(ctx, "rel", 3, 0)
	if err != nil || len(entries) != 1 || entries[0].Kind != core.EventKindSessionReleased {
		t.Fatalf("stored after the claim = %+v, %v", entries, err)
	}
	if err := writer.Release(ctx); err != nil || len(published) != 2 {
		t.Fatalf("a second Release published %v, %v", testkit.KindsOf(published), err)
	}
}

// failingAppend fails every Append once armed.
type failingAppend struct {
	store.Records

	fail bool
}

func (s *failingAppend) Append(ctx context.Context, id string, after uint64, entries []record.Entry, h record.Header) error {
	if s.fail {
		return errors.New("disk full")
	}
	return s.Records.Append(ctx, id, after, entries, h)
}

func TestPublisherReceivesNothingOfAFailedWrite(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := &failingAppend{Records: store.NewMemoryStore()}
	var published []core.Event
	writer, err := store.CreateWriter(ctx, st, record.New(), "instance-a", store.WithPublisher(func(e core.Event) { published = append(published, e) }))
	if err != nil {
		t.Fatal(err)
	}
	published = nil
	st.fail = true
	writer.Record().Set("agent", "support")
	if err := writer.Flush(ctx); err == nil || !models.IsCode(err, models.CodeStoreFailure) {
		t.Fatalf("Flush = %v, want a store failure", err)
	}
	if len(published) != 0 {
		t.Fatalf("an Event of a failed write was published: %v", testkit.KindsOf(published))
	}
	st.fail = false
	if err := writer.Release(ctx); err == nil || len(published) != 0 {
		t.Fatalf("a Writer that failed went on: %v, published %v", err, testkit.KindsOf(published))
	}
}

// slowStore takes a while over every write, so that another goroutine can
// come in between the steps of one.
type slowStore struct{ *store.MemoryStore }

func (s slowStore) Append(ctx context.Context, id string, after uint64, entries []record.Entry, h record.Header) error {
	time.Sleep(time.Millisecond)
	return s.MemoryStore.Append(ctx, id, after, entries, h)
}

// Write returns the Events it was given, numbered and stored, while another
// goroutine changes the Record and flushes it: the Flush cannot take them
// between their numbering and their write.
func TestWriteReturnsItsOwnEventsWhileAnotherGoroutineFlushes(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	writer, err := store.CreateWriter(ctx, slowStore{store.NewMemoryStore()}, record.New(), "instance-a")
	if err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			writer.Record().Set("k", strconv.Itoa(i))
			if err := writer.Flush(ctx); err != nil {
				t.Error(err)
				return
			}
		}
	})
	defer func() {
		close(stop)
		wg.Wait()
	}()
	for i := range 50 {
		message := models.UserMessage(strconv.Itoa(i))
		if err := writer.Append(message); err != nil {
			t.Fatal(err)
		}
		written, err := writer.Write(ctx, []core.Event{journaltest.MessageEvent(message)})
		if err != nil {
			t.Fatal(err)
		}
		var own []core.Event
		for _, event := range written {
			if _, ok := event.(core.MessageCommitted); ok {
				own = append(own, event)
			}
		}
		if len(own) != 1 || own[0].Head().Number == 0 {
			t.Fatalf("write %d returned %d of its own Events (%d in all), want 1, numbered", i, len(own), len(written))
		}
	}
}
