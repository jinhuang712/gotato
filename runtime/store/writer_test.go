package store_test

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/internal/journaltest"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/runtime/store"
)

func TestStaleCopyCannotOverwriteANewerRecord(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := store.NewMemoryStore()
	first, err := store.CreateWriter(ctx, st, record.New(), "instance-a")
	if err != nil {
		t.Fatal(err)
	}
	id := first.Record().ID()
	second, err := store.OpenWriter(ctx, st, id, "instance-b")
	if err != nil {
		t.Fatal(err)
	}
	if claim := second.Record().Claim(); claim.Instance != "instance-b" || claim.Epoch != 2 {
		t.Fatalf("claim = %+v, want instance-b at epoch 2", claim)
	}
	journaltest.Commit(t, second, models.UserMessage("from b"))
	_ = first.Record().Append(models.UserMessage("from a, stale"))
	_, err = first.Write(ctx, []core.Event{journaltest.MessageEvent(models.UserMessage("from a, stale"))})
	if !errors.Is(err, store.ErrConflict) || !models.IsCode(err, models.CodeConflict) {
		t.Fatalf("stale Flush = %v, want a conflict", err)
	}
	if again := first.Flush(ctx); !errors.Is(again, store.ErrConflict) {
		t.Fatalf("a Writer that failed wrote again: %v", again)
	}
	stored, err := store.Open(ctx, st, id)
	if err != nil {
		t.Fatal(err)
	}
	if messages := stored.Messages(); len(messages) != 1 || models.TextOf(messages[0]) != "from b" {
		t.Fatalf("stored = %+v, want only the newer writer's Message", messages)
	}
}

func TestCreateRefusesATakenID(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := store.NewMemoryStore()
	if _, err := store.CreateWriter(ctx, st, record.New(record.WithID("taken")), "instance-a"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateWriter(ctx, st, record.New(record.WithID("taken")), "instance-b"); !errors.Is(err, store.ErrExists) {
		t.Fatalf("Create = %v, want ErrExists", err)
	}
}

// A new Record is busy until its Writer releases it, as one that OpenWriter
// opens is, so another Instance does not take it as idle while its first Run
// is still going. WithIdle, for a Record that nothing runs against, writes the
// release in the same write.
func TestCreateIsBusyUntilReleasedUnlessIdle(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := store.NewMemoryStore()
	busy, err := store.CreateWriter(ctx, st, record.New(record.WithID("busy")), "instance-a")
	if err != nil {
		t.Fatal(err)
	}
	if loaded, err := st.Load(ctx, "busy"); err != nil || !heldOf(t, loaded) || loaded.Seq != 2 {
		t.Fatalf("a new Record = %+v, %v; want busy at head 2", loaded.Header.Info, err)
	}
	if err := busy.Release(ctx); err != nil {
		t.Fatal(err)
	}
	if loaded, err := st.Load(ctx, "busy"); err != nil || heldOf(t, loaded) || loaded.Seq != 3 {
		t.Fatalf("after Release = %+v, %v; want idle at head 3", loaded.Header.Info, err)
	}
	if kinds := journaltest.StoredKinds(t, st, "busy", 0); len(kinds) != 3 || kinds[2] != core.EventKindSessionReleased {
		t.Fatalf("entries = %v, want session_created, session_claimed, session_released", kinds)
	}

	var published []core.Event
	if _, err := store.CreateWriter(ctx, st, record.New(record.WithID("idle")), "instance-a", store.WithIdle(), store.WithPublisher(func(e core.Event) { published = append(published, e) })); err != nil {
		t.Fatal(err)
	}
	if loaded, err := st.Load(ctx, "idle"); err != nil || heldOf(t, loaded) || loaded.Seq != 3 {
		t.Fatalf("an idle Record = %+v, %v; want idle at head 3", loaded.Header.Info, err)
	}
	if len(published) != 3 || published[2].Kind() != core.EventKindSessionReleased || published[2].Head().Number != 3 {
		t.Fatalf("published = %v, want the three Events of the write, release last", published)
	}
}

// A Writer that released its Record can claim it again, from memory, while the
// store's head is still the Record's: the Claim keeps its Epoch, and nothing is
// loaded. Once another Instance has written, the copy is stale, and the claim
// is refused.
func TestResumeClaimsAReleasedRecordAgainWhileItsHeadIsCurrent(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := store.NewMemoryStore()
	writer, err := store.CreateWriter(ctx, st, record.New(), "instance-a")
	if err != nil {
		t.Fatal(err)
	}
	id := writer.Record().ID()
	if err := writer.Release(ctx); err != nil {
		t.Fatal(err)
	}
	stale, err := writer.Stale(ctx)
	if err != nil || stale {
		t.Fatalf("Stale of a current copy = %v, %v", stale, err)
	}
	if err := writer.Resume(ctx); err != nil {
		t.Fatal(err)
	}
	if claim := writer.Record().Claim(); claim.Instance != "instance-a" || claim.Epoch != 1 {
		t.Fatalf("claim = %+v, want instance-a at epoch 1", claim)
	}
	if err := writer.Release(ctx); err != nil {
		t.Fatal(err)
	}
	loaded, err := st.Load(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Seq != writer.Record().Head() || heldOf(t, loaded) {
		t.Fatalf("store head %d busy %v, want the copy's head %d, idle", loaded.Seq, heldOf(t, loaded), writer.Record().Head())
	}

	other, err := store.OpenWriter(ctx, st, id, "instance-b")
	if err != nil {
		t.Fatal(err)
	}
	if err := other.Release(ctx); err != nil {
		t.Fatal(err)
	}
	if stale, err := writer.Stale(ctx); err != nil || !stale {
		t.Fatalf("Stale after another Instance wrote = %v, %v, want true", stale, err)
	}
	if err := writer.Resume(ctx); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("Resume of a stale copy = %v, want a conflict", err)
	}
	if again := writer.Resume(ctx); again == nil {
		t.Fatal("a Writer that failed resumed")
	}
}

func TestStaleOfADeletedRecordIsNotFound(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := store.NewMemoryStore()
	writer, err := store.CreateWriter(ctx, st, record.New(), "instance-a", store.WithIdle())
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Delete(ctx, writer.Record().ID()); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Stale(ctx); !errors.Is(err, record.ErrNotFound) {
		t.Fatalf("Stale of a deleted Record = %v, want not found", err)
	}
}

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
	if got := journaltest.KindsOf(published); len(got) != 2 || got[0] != core.EventKindSessionCreated || got[1] != core.EventKindSessionClaimed {
		t.Fatalf("Create published %v", got)
	}
	writer.Record().Set("agent", "support")
	if err := writer.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	if got := journaltest.KindsOf(published); len(got) != 3 || got[2] != core.EventKindMetadataChanged {
		t.Fatalf("Flush published %v", got)
	}
	// What a live Session writes through Write is returned to it, and sent by
	// the publisher before Write returns.
	events, err := writer.Write(ctx, []core.Event{journaltest.MessageEvent(models.UserMessage("hi"))})
	if err != nil || len(events) != 1 {
		t.Fatalf("Write = %v, %v", events, err)
	}
	if got := journaltest.KindsOf(published); len(got) != 4 || got[3] != core.EventKindMessageCommitted {
		t.Fatalf("Write published %v", got)
	}
	if err := writer.Flush(ctx); err != nil || len(published) != 4 {
		t.Fatalf("a Flush with nothing queued published %v, %v", journaltest.KindsOf(published), err)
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
	if got := journaltest.KindsOf(published); len(got) != 1 || got[0] != core.EventKindSessionClaimed || published[0].Head().Number != 3 {
		t.Fatalf("OpenWriter published %v", got)
	}
	if err := writer.Release(ctx); err != nil {
		t.Fatal(err)
	}
	if got := journaltest.KindsOf(published); len(got) != 2 || got[1] != core.EventKindSessionReleased || published[1].Head().Number != 4 {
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
		t.Fatalf("a second Release published %v, %v", journaltest.KindsOf(published), err)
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
		t.Fatalf("an Event of a failed write was published: %v", journaltest.KindsOf(published))
	}
	st.fail = false
	if err := writer.Release(ctx); err == nil || len(published) != 0 {
		t.Fatalf("a Writer that failed went on: %v, published %v", err, journaltest.KindsOf(published))
	}
}

// A Checkpoint keeps the Claim: a load that starts at a compaction_ended still
// names the Writer and its Epoch, so another Instance's holder check sees a
// live holder, and a later Claim continues the Epoch.
func TestCheckpointKeepsTheClaim(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := store.NewMemoryStore()
	r := record.New(record.WithMessages(models.UserMessage("a"), models.UserMessage("b")))
	if _, err := store.CreateWriter(ctx, st, r, "instance-a", store.WithIdle()); err != nil {
		t.Fatal(err)
	}
	wa, err := store.OpenWriter(ctx, st, r.ID(), "instance-a")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wa.Record().CloseSegment(core.CompactionWhyPastCeiling, core.Segment{Messages: []models.Message{models.UserMessage("summary")}}, nil, nil); err != nil {
		t.Fatal(err)
	}
	if err := wa.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	var seen record.Claim
	var seenBusy bool
	wb, err := store.OpenWriter(ctx, st, r.ID(), "instance-b", store.WithHolderCheck(func(_ context.Context, holder record.Claim, busy bool) error {
		seen, seenBusy = holder, busy
		return nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	if seen != (record.Claim{Instance: "instance-a", Epoch: 1}) || !seenBusy {
		t.Fatalf("the holder check saw %+v busy=%v, want instance-a at epoch 1, busy", seen, seenBusy)
	}
	if claim := wb.Record().Claim(); claim != (record.Claim{Instance: "instance-b", Epoch: 2}) {
		t.Fatalf("claim = %+v, want instance-b at epoch 2", claim)
	}
	events, err := store.StoredEvents(ctx, st, r.ID(), 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	var claimed core.SessionClaimed
	for _, event := range events {
		if c, ok := event.(core.SessionClaimed); ok {
			claimed = c
		}
	}
	if claimed.Instance != "instance-b" || claimed.From != "instance-a" {
		t.Fatalf("last claim = %+v, want instance-b from instance-a", claimed)
	}
}

// TestReopeningByTheHolderWritesTheClaimAgain: the Instance that holds the
// Claim writes it again when it opens the Record again, with the same Epoch.
// The write marks the Record busy in the store, at the next position, so another
// Instance that claims it at the same moment loses that position, or wins it.
func TestReopeningByTheHolderWritesTheClaimAgain(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := store.NewMemoryStore()
	created, err := store.CreateWriter(ctx, st, record.New(), "instance-a", store.WithIdle())
	if err != nil {
		t.Fatal(err)
	}
	id := created.Record().ID()
	before, err := st.Load(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := store.OpenWriter(ctx, st, id, "instance-a")
	if err != nil {
		t.Fatal(err)
	}
	if stats := reopened.Stats(); stats.Writes != 1 {
		t.Fatalf("reopening wrote %d times, want one claim", stats.Writes)
	}
	if claim := reopened.Record().Claim(); claim != (record.Claim{Instance: "instance-a", Epoch: 1}) {
		t.Fatalf("claim = %+v, want instance-a still at epoch 1", claim)
	}
	events, err := store.StoredEvents(ctx, st, id, before.Seq, 0)
	if err != nil || len(events) != 1 || events[0].Head().Number != before.Seq+1 {
		t.Fatalf("written after the head = %v, %v; want one claim at %d", events, err, before.Seq+1)
	}
	claimed, ok := events[0].(core.SessionClaimed)
	if !ok || claimed.Epoch != 1 || claimed.Instance != "instance-a" || claimed.Why != core.ClaimWhyIdle {
		t.Fatalf("event = %+v, want session_claimed, epoch 1, idle", events[0])
	}
	after, err := st.Load(ctx, id)
	if err != nil || !heldOf(t, after) {
		t.Fatalf("summary = %+v, %v; want busy", after.Header.Info, err)
	}
	if err := reopened.Release(ctx); err != nil {
		t.Fatal(err)
	}
	if released, err := st.Load(ctx, id); err != nil || heldOf(t, released) {
		t.Fatalf("summary after Release = %+v, %v; want idle", released.Header.Info, err)
	}
	if _, err := store.View(ctx, st, id); err != nil {
		t.Fatalf("a Record with a repeated claim does not load: %v", err)
	}
}

// Create writes the Record's state as session_created, and the first Claim as
// session_claimed: Entries 1 and 2, numbered like the Events they hold.
func TestCreateWritesSessionCreatedThenTheFirstClaim(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := store.NewMemoryStore()
	rec := record.New(record.WithID("c1"), record.WithMetadata(map[string]string{"app": "test"}), record.WithMessages(models.UserMessage("history")))
	if _, err := store.CreateWriter(ctx, st, rec, "instance-a"); err != nil {
		t.Fatal(err)
	}
	entries, err := st.Log(ctx, "c1", 0, 0)
	if err != nil || len(entries) != 2 {
		t.Fatalf("log = %+v, %v; want two Entries", entries, err)
	}
	if entries[0].Kind != core.EventKindSessionCreated || entries[1].Kind != core.EventKindSessionClaimed {
		t.Fatalf("kinds = %s, %s", entries[0].Kind, entries[1].Kind)
	}
	for i, entry := range entries {
		event, err := entry.Event("c1")
		if err != nil {
			t.Fatal(err)
		}
		if entry.Seq != uint64(i+1) || event.Head().Number != entry.Seq {
			t.Fatalf("entry %d: Seq %d, event number %d", i, entry.Seq, event.Head().Number)
		}
	}
	created, _ := entries[0].Event("c1")
	c, ok := created.(core.SessionCreated)
	if !ok {
		t.Fatalf("created = %T, want core.SessionCreated", created)
	}
	if len(c.Messages) != 1 || c.Metadata["app"] != "test" {
		t.Fatalf("session_created = %+v", c)
	}
	claimed, _ := entries[1].Event("c1")
	claim, ok := claimed.(core.SessionClaimed)
	if !ok {
		t.Fatalf("claimed = %T, want core.SessionClaimed", claimed)
	}
	if claim.Instance != "instance-a" || claim.Epoch != 1 || claim.Why != core.ClaimWhyNewSession || claim.From != "" {
		t.Fatalf("session_claimed = %+v", claim)
	}
	if rec.Head() != 2 {
		t.Fatalf("Head = %d, want 2", rec.Head())
	}
}

// A Claim says why: idle when the holder had let the Session go, writer_gone
// when it had not and is not alive, waited when the caller waited for it.
func TestOpeningAnotherInstancesRecordWritesAClaimWithItsReason(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	cases := []struct {
		name    string
		prepare func(t *testing.T, st store.Records, id string)
		options []store.WriterOption
		why     core.ClaimWhy
	}{
		{
			name: "idle",
			prepare: func(t *testing.T, st store.Records, id string) {
				t.Helper()
				writer, err := store.OpenWriter(ctx, st, id, "instance-a")
				if err != nil {
					t.Fatal(err)
				}
				if err := writer.Release(ctx); err != nil {
					t.Fatal(err)
				}
			},
			why: core.ClaimWhyIdle,
		},
		{
			name: "writer_gone: busy holder",
			prepare: func(t *testing.T, st store.Records, id string) {
				t.Helper()
				if _, err := store.OpenWriter(ctx, st, id, "instance-a"); err != nil {
					t.Fatal(err)
				}
			},
			why: core.ClaimWhyWriterGone,
		},
		{
			name: "writer_gone: a Run that never ended",
			prepare: func(t *testing.T, st store.Records, id string) {
				writer, err := store.OpenWriter(ctx, st, id, "instance-a")
				if err != nil {
					t.Fatal(err)
				}
				if _, err := writer.Write(ctx, []core.Event{core.RunStarted{Header: core.NewHeader("", "run-1", 0)}}); err != nil {
					t.Fatal(err)
				}
				if err := writer.Release(ctx); err != nil {
					t.Fatal(err)
				}
			},
			why: core.ClaimWhyWriterGone,
		},
		{
			name: "waited",
			prepare: func(t *testing.T, st store.Records, id string) {
				t.Helper()
				writer, err := store.OpenWriter(ctx, st, id, "instance-a")
				if err != nil {
					t.Fatal(err)
				}
				if err := writer.Release(ctx); err != nil {
					t.Fatal(err)
				}
			},
			options: []store.WriterOption{store.WithWaited()},
			why:     core.ClaimWhyWaited,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st := store.NewMemoryStore()
			created, err := store.CreateWriter(ctx, st, record.New(), "instance-a")
			if err != nil {
				t.Fatal(err)
			}
			id := created.Record().ID()
			tc.prepare(t, st, id)
			head, err := st.Load(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			second, err := store.OpenWriter(ctx, st, id, "instance-b", tc.options...)
			if err != nil {
				t.Fatal(err)
			}
			if claim := second.Record().Claim(); claim != (record.Claim{Instance: "instance-b", Epoch: 2}) {
				t.Fatalf("claim = %+v, want instance-b at epoch 2", claim)
			}
			events, err := store.StoredEvents(ctx, st, id, head.Seq, 0)
			if err != nil || len(events) == 0 {
				t.Fatalf("written = %v, %v", events, err)
			}
			claimed, ok := events[0].(core.SessionClaimed)
			if !ok {
				t.Fatalf("first Event written = %s, want session_claimed", events[0].Kind())
			}
			if claimed.Epoch != 2 || claimed.Instance != "instance-b" || claimed.From != "instance-a" || claimed.Why != tc.why || claimed.Number != head.Seq+1 {
				t.Fatalf("session_claimed = %+v, want epoch 2 from instance-a, why %s at %d", claimed, tc.why, head.Seq+1)
			}
		})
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
