package record_test

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/journaltest"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

// messageQueued is the Event of a user message that begins to wait in run-1.
func messageQueued(id string, source core.MessageSource) core.Event {
	return core.MessageQueued{Header: core.NewHeader("", "run-1", 1), Message: idMessage(id, "user", "text of "+id), Source: source}
}

// messageDropped is the Event of a user message that waits no more.
func messageDropped(id string, source core.MessageSource, why core.DropWhy) core.Event {
	return core.MessageDropped{Header: core.NewHeader("", "run-1", 1), MessageID: models.MessageID(id), Source: source, Why: why}
}

// goneDrop is what a takeover writes for a message queued in run-1.
func goneDrop(id string, source core.MessageSource) string {
	return dropText(core.MessageDropped{Header: core.NewHeader("", "run-1", 0), MessageID: models.MessageID(id), Source: source, Why: core.DropWhyWriterGone})
}

func dropText(e core.MessageDropped) string {
	return fmt.Sprintf("%s %s of %q: %s", e.Source, e.MessageID, e.RunID, e.Why)
}

// dropsAfter are the drops that the store holds after an Entry, in order.
func dropsAfter(t *testing.T, st store.Records, id string, after uint64) []string {
	t.Helper()
	events, err := store.StoredEvents(t.Context(), st, id, after, 0)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, event := range events {
		if dropped, ok := event.(core.MessageDropped); ok {
			out = append(out, dropText(dropped))
		}
	}
	return out
}

// closeAll closes a Segment and writes the Checkpoint that lists it.
func closeAll(t *testing.T, w *store.Writer) {
	t.Helper()
	if _, err := w.Record().CloseSegment(core.CompactionWhyPastCeiling, rendered(0, "one", "two"), nil, nil); err != nil {
		t.Fatal(err)
	}
	if err := w.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
}

// A load starts at the last Checkpoint, so the Checkpoint says which messages
// waited then: a takeover drops each of them once, in the order they were
// queued, and none that a Run took or that was dropped, on either side of it.
func TestATakeoverDropsWhatWaitedAtACheckpoint(t *testing.T) {
	t.Parallel()
	const steer, followUp, interrupt = core.MessageSourceSteer, core.MessageSourceFollowUp, core.MessageSourceInterrupt
	started := core.RunStarted{Header: core.NewHeader("", "run-1", 0)}
	committed := func(id string) core.Event { return journaltest.MessageEvent(idMessage(id, "user", "text of "+id)) }
	for name, tc := range map[string]struct {
		// spans are the Events between two Checkpoints.
		spans [][]core.Event
		drops []string
	}{
		"it waits": {
			[][]core.Event{{started, messageQueued("m1", followUp)}, {}},
			[]string{goneDrop("m1", followUp)},
		},
		"more wait after each Checkpoint": {
			[][]core.Event{{started, messageQueued("m1", followUp), messageQueued("m2", steer)}, {messageQueued("m3", interrupt)}, {}, {messageQueued("m4", steer)}},
			[]string{goneDrop("m1", followUp), goneDrop("m2", steer), goneDrop("m3", interrupt), goneDrop("m4", steer)},
		},
		"resolved before it": {
			[][]core.Event{{started, messageQueued("m1", steer), messageQueued("m2", followUp), committed("m1"), messageDropped("m2", followUp, core.DropWhyWithdrawn)}, {}},
			nil,
		},
		"resolved after it": {
			[][]core.Event{
				{started, messageQueued("m1", steer), messageQueued("m2", followUp), messageQueued("m3", followUp), messageQueued("m4", steer)},
				{committed("m1"), messageDropped("m2", followUp, core.DropWhyWithdrawn), messageDropped("m4", steer, core.DropWhyCommitFailed)},
				{},
			},
			[]string{goneDrop("m3", followUp)},
		},
		"a notice waits on": {
			[][]core.Event{{started, noticeQueued("n1"), messageQueued("m1", steer)}, {}},
			[]string{goneDrop("m1", steer)},
		},
	} {
		for kind, st := range segmentStores(t) {
			t.Run(name+"/"+kind, func(t *testing.T) {
				t.Parallel()
				w, err := store.CreateWriter(t.Context(), st, record.New(record.WithID("source")), "instance-a")
				if err != nil {
					t.Fatal(err)
				}
				for i, span := range tc.spans {
					if i > 0 {
						closeAll(t, w)
					}
					for _, event := range span {
						if e, ok := event.(core.MessageCommitted); ok {
							journaltest.Commit(t, w, e.Message)
							continue
						}
						write(t, w, event)
					}
				}
				head := w.Record().Head()
				notices := waiting(w.Record())

				// A read drops nothing, however often.
				for range 2 {
					if _, err := store.Open(t.Context(), st, "source"); err != nil {
						t.Fatal(err)
					}
				}
				if got := journaltest.StoredKinds(t, st, "source", head); len(got) != 0 {
					t.Fatalf("a read wrote %v", got)
				}
				// The second takeover, which loads what the first compacted, finds
				// nothing left to drop.
				for _, instance := range []string{"instance-b", "instance-c"} {
					next, err := store.OpenWriter(t.Context(), st, "source", instance)
					if err != nil {
						t.Fatal(err)
					}
					if got := waiting(next.Record()); !slices.Equal(got, notices) {
						t.Errorf("%s: the notices %v wait, want %v", instance, got, notices)
					}
					closeAll(t, next)
				}
				if got := dropsAfter(t, st, "source", head); !slices.Equal(got, tc.drops) {
					t.Errorf("the takeovers dropped %q, want %q", got, tc.drops)
				}
			})
		}
	}
}

// A Checkpoint names the messages that wait and does not copy them: each is in
// its message_queued. One written while none waits is as it always was.
func TestACheckpointNamesTheMessagesThatWait(t *testing.T) {
	t.Parallel()
	st := store.NewMemoryStore()
	w, err := store.CreateWriter(t.Context(), st, record.New(record.WithID("source")), "instance-a")
	if err != nil {
		t.Fatal(err)
	}
	closeAll(t, w)
	write(t, w, messageQueued("m1", core.MessageSourceFollowUp))
	closeAll(t, w)
	entries, err := st.Log(t.Context(), "source", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	var ended []string
	for _, entry := range entries {
		if entry.Kind == core.EventKindCompactionEnded {
			ended = append(ended, string(entry.Data))
		}
	}
	const want = `"queued":[{"message_id":"m1","source":"follow_up","run_id":"run-1"}]`
	if len(ended) != 2 || strings.Contains(ended[0], `"queued"`) || !strings.Contains(ended[1], want) || strings.Contains(ended[1], "text of m1") {
		t.Errorf("the Checkpoints read %q, want none that waits and then %s", ended, want)
	}
}

// Messages are queued while a compaction writes its Checkpoint. Each Checkpoint
// lists those whose Entries come before it, and no other, so a load that starts
// at any of them knows of every message.
func TestNoMessageIsLostToACheckpointWrittenMeanwhile(t *testing.T) {
	t.Parallel()
	const senders, each, compactions = 4, 20, 10
	st := store.NewMemoryStore()
	w, err := store.CreateWriter(t.Context(), st, record.New(record.WithID("source")), "instance-a")
	if err != nil {
		t.Fatal(err)
	}
	var sending sync.WaitGroup
	for sender := range senders {
		sending.Go(func() {
			for i := range each {
				if _, err := w.Write(t.Context(), []core.Event{messageQueued(fmt.Sprintf("m%d-%d", sender, i), core.MessageSourceSteer)}); err != nil {
					t.Error(err)
				}
			}
		})
	}
	for range compactions {
		closeAll(t, w)
	}
	sending.Wait()
	closeAll(t, w)
	head := w.Record().Head()

	events, err := store.StoredEvents(t.Context(), st, "source", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	var names, drops []string
	for _, event := range events {
		switch e := event.(type) {
		case core.MessageQueued:
			names = append(names, fmt.Sprintf(`{"message_id":%q,"source":"steer","run_id":"run-1"}`, e.Message.ID))
			drops = append(drops, goneDrop(string(e.Message.ID), core.MessageSourceSteer))
		case core.CompactionEnded:
			data, err := core.MarshalEvent(e)
			if err != nil {
				t.Fatal(err)
			}
			if len(names) > 0 && !strings.Contains(string(data), `"queued":[`+strings.Join(names, ",")+`]`) {
				t.Errorf("the Checkpoint %d does not list the %d messages queued before it: %s", e.Number, len(names), data)
			}
		}
	}
	if len(drops) != senders*each {
		t.Fatalf("%d messages were queued, want %d", len(drops), senders*each)
	}
	if _, err := store.OpenWriter(t.Context(), st, "source", "instance-b"); err != nil {
		t.Fatal(err)
	}
	if got := dropsAfter(t, st, "source", head); !slices.Equal(got, drops) {
		t.Errorf("the takeover dropped %d messages, want the %d queued, in order", len(got), len(drops))
	}
}

// A Record that is first stored while messages wait starts a log that has no
// message_queued of them, so a takeover owes them no drop in it.
func TestStoringARecordForgetsWhatWaitedBeforeItsLog(t *testing.T) {
	t.Parallel()
	for kind, st := range segmentStores(t) {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			rec := record.New(record.WithID("source"))
			write(t, rec, messageQueued("before", core.MessageSourceSteer))
			w, err := store.CreateWriter(t.Context(), st, rec, "instance-a")
			if err != nil {
				t.Fatal(err)
			}
			write(t, w, messageQueued("after", core.MessageSourceSteer))
			closeAll(t, w)
			if _, err := store.OpenWriter(t.Context(), st, "source", "instance-b"); err != nil {
				t.Fatal(err)
			}
			if got, want := dropsAfter(t, st, "source", 0), []string{goneDrop("after", core.MessageSourceSteer)}; !slices.Equal(got, want) {
				t.Errorf("the takeover dropped %q, want %q", got, want)
			}
		})
	}
}
