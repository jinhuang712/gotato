package store_test

import (
	"context"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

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
	wb, err := store.LoadWriter(ctx, st, r.ID(), "instance-b")
	if err != nil {
		t.Fatal(err)
	}
	if seen, busy := wb.Record().Holder(); seen != (record.Claim{Instance: "instance-a", Epoch: 1}) || !busy {
		t.Fatalf("before its claim a Writer sees %+v busy=%v, want instance-a at epoch 1, busy", seen, busy)
	}
	if err := store.Claim(wb, ctx, store.ClaimWhyOf(wb.Record()), nil); err != nil {
		t.Fatal(err)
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
		// waited has the claim made by an Instance that waited for the holder.
		waited bool
		why    core.ClaimWhy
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
				t.Helper()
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
			waited: true,
			why:    core.ClaimWhyWaited,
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
			second, err := store.LoadWriter(ctx, st, id, "instance-b")
			if err != nil {
				t.Fatal(err)
			}
			why := store.ClaimWhyOf(second.Record())
			if tc.waited {
				why = core.ClaimWhyWaited
			}
			if err := store.Claim(second, ctx, why, nil); err != nil {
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
