package store_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/journaltest"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"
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
	if loaded, err := st.Load(ctx, "busy"); err != nil || !testkit.Held(loaded) || loaded.Seq != 2 {
		t.Fatalf("a new Record = %+v, %v; want busy at head 2", loaded.Header.Info, err)
	}
	if err := busy.Release(ctx); err != nil {
		t.Fatal(err)
	}
	if loaded, err := st.Load(ctx, "busy"); err != nil || testkit.Held(loaded) || loaded.Seq != 3 {
		t.Fatalf("after Release = %+v, %v; want idle at head 3", loaded.Header.Info, err)
	}
	if kinds := journaltest.StoredKinds(t, st, "busy", 0); len(kinds) != 3 || kinds[2] != core.EventKindSessionReleased {
		t.Fatalf("entries = %v, want session_created, session_claimed, session_released", kinds)
	}

	var published []core.Event
	publish := store.WithPublisher(func(e core.Event) { published = append(published, e) })
	if _, err := store.CreateWriter(ctx, st, record.New(record.WithID("idle")), "instance-a", store.WithIdle(), publish); err != nil {
		t.Fatal(err)
	}
	if loaded, err := st.Load(ctx, "idle"); err != nil || testkit.Held(loaded) || loaded.Seq != 3 {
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
func TestAWriterClaimsAReleasedRecordAgainWhileItsHeadIsCurrent(t *testing.T) {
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
	if err := store.Claim(writer, ctx, core.ClaimWhyIdle, nil); err != nil {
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
	if loaded.Seq != writer.Record().Head() || testkit.Held(loaded) {
		t.Fatalf("store head %d busy %v, want the copy's head %d, idle", loaded.Seq, testkit.Held(loaded), writer.Record().Head())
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
	if err := store.Claim(writer, ctx, core.ClaimWhyIdle, nil); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("Claim of a stale copy = %v, want a conflict", err)
	}
	if again := store.Claim(writer, ctx, core.ClaimWhyIdle, nil); again == nil {
		t.Fatal("a Writer that failed claimed the Record")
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
