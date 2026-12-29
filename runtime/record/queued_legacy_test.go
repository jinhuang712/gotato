package record_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

// The Entries of a Record as v0.3.10 stored them, where message_queued names
// its message by a message_id of its own and holds no message. The writer,
// instance-a, stopped with the Run open.
const (
	queuedLogStart = `{"seq":1,"kind":"session_created","layer":"fact","at":"2026-12-28T18:03:44Z","instance":"instance-a","data":{"kind":"session_created","time":"2026-12-28T18:03:44Z","session_id":"legacy","number":1,"created_at":"2026-12-28T18:03:44Z","record_epoch":"7f564a18b7916b83"}},
{"seq":2,"kind":"session_claimed","layer":"fact","at":"2026-12-28T18:03:44Z","instance":"instance-a","data":{"kind":"session_claimed","time":"2026-12-28T18:03:44Z","session_id":"legacy","number":2,"instance":"instance-a","epoch":1,"why":"new_session"}},
{"seq":3,"kind":"run_started","layer":"fact","at":"2026-12-28T18:03:44Z","instance":"instance-a","data":{"kind":"run_started","time":"2026-12-28T18:03:44Z","session_id":"legacy","number":3,"run_id":"run-1","turn":1}}`
	legacyQueued   = `{"seq":4,"kind":"message_queued","layer":"fact","at":"2026-12-28T18:03:44Z","instance":"instance-a","data":{"kind":"message_queued","time":"2026-12-28T18:03:44Z","session_id":"legacy","number":4,"run_id":"run-1","turn":1,"message_id":"m-steer","source":"steer"}}`
	currentQueued  = `{"seq":4,"kind":"message_queued","layer":"fact","at":"2026-12-28T18:03:44Z","instance":"instance-a","data":{"kind":"message_queued","time":"2026-12-28T18:03:44Z","session_id":"legacy","number":4,"run_id":"run-1","turn":1,"message":{"id":"m-steer","role":"user","parts":[{"kind":"text","text":"steer"}]},"source":"steer"}}`
	steerCommitted = `{"seq":5,"kind":"message_committed","layer":"fact","at":"2026-12-28T18:03:44Z","instance":"instance-a","data":{"kind":"message_committed","time":"2026-12-28T18:03:44Z","session_id":"legacy","number":5,"run_id":"run-1","turn":1,"message":{"id":"m-steer","role":"user","parts":[{"kind":"text","text":"steer"}]},"source":"steer"}}`
	steerDropped   = `{"seq":5,"kind":"message_dropped","layer":"fact","at":"2026-12-28T18:03:44Z","instance":"instance-a","data":{"kind":"message_dropped","time":"2026-12-28T18:03:44Z","session_id":"legacy","number":5,"run_id":"run-1","turn":1,"message_id":"m-steer","source":"steer","why":"run_ended"}}`

	// A Checkpoint of the open Run: an earlier version wrote it without the
	// messages that wait.
	earlierCheckpoint = `{"seq":5,"kind":"compaction_ended","layer":"fact","at":"2026-12-28T18:03:44Z","instance":"instance-a","data":{"kind":"compaction_ended","time":"2026-12-28T18:03:44Z","session_id":"legacy","number":5,"instance":"instance-a","epoch":1,"why":"past_ceiling","messages":[],"runs":1,"running":"run-1"}}`
	currentCheckpoint = `{"seq":5,"kind":"compaction_ended","layer":"fact","at":"2026-12-28T18:03:44Z","instance":"instance-a","data":{"kind":"compaction_ended","time":"2026-12-28T18:03:44Z","session_id":"legacy","number":5,"instance":"instance-a","epoch":1,"why":"past_ceiling","messages":[],"runs":1,"running":"run-1","queued":[{"message_id":"m-steer","source":"steer","run_id":"run-1"}]}}`
)

// A takeover drops the messages the last writer queued and did not resolve,
// each once and by its ID, and no message that was delivered or dropped,
// whichever version stored the message_queued.
func TestTakeoverDropsOnlyTheQueuedMessagesNothingResolved(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		log  []string
		// drops is the number of message_dropped the takeover writes.
		drops int
	}{
		{"legacy, delivered", []string{queuedLogStart, legacyQueued, steerCommitted}, 0},
		{"legacy, dropped", []string{queuedLogStart, legacyQueued, steerDropped}, 0},
		{"legacy, unresolved", []string{queuedLogStart, legacyQueued}, 1},
		{"current, delivered", []string{queuedLogStart, currentQueued, steerCommitted}, 0},
		{"current, unresolved", []string{queuedLogStart, currentQueued}, 1},
		{"legacy, unresolved at a Checkpoint", []string{queuedLogStart, legacyQueued, currentCheckpoint}, 1},
		{"current, unresolved at a Checkpoint", []string{queuedLogStart, currentQueued, currentCheckpoint}, 1},
		// A load does not read what is before the Checkpoint, which does not say.
		{"unresolved at an earlier version's Checkpoint", []string{queuedLogStart, currentQueued, earlierCheckpoint}, 0},
	} {
		for kind, st := range segmentStores(t) {
			t.Run(tc.name+"/"+kind, func(t *testing.T) {
				t.Parallel()
				ctx := context.Background()
				var entries []record.Entry
				if err := json.Unmarshal([]byte("["+strings.Join(tc.log, ",")+"]"), &entries); err != nil {
					t.Fatal(err)
				}
				if err := st.Create(ctx, "legacy", entries, record.Header{Epoch: "7f564a18b7916b83", Info: record.Info{ID: "legacy"}}); err != nil {
					t.Fatal(err)
				}
				// The second takeover finds nothing left to drop.
				for _, instance := range []string{"instance-b", "instance-c"} {
					if _, err := store.OpenWriter(ctx, st, "legacy", instance); err != nil {
						t.Fatal(err)
					}
				}
				after, err := st.Log(ctx, "legacy", 0, 0)
				if err != nil {
					t.Fatal(err)
				}
				var drops []core.MessageDropped
				for _, entry := range after[len(entries):] {
					event, err := entry.Event("")
					if err != nil {
						t.Fatal(err)
					}
					if dropped, ok := event.(core.MessageDropped); ok {
						drops = append(drops, dropped)
					}
				}
				if len(drops) != tc.drops {
					t.Fatalf("the takeovers wrote the drops %+v, want %d", drops, tc.drops)
				}
				for _, dropped := range drops {
					if dropped.MessageID != "m-steer" || dropped.Source != core.MessageSourceSteer || dropped.RunID != models.RunID("run-1") || dropped.Why != core.DropWhyWriterGone {
						t.Errorf("message_dropped = %+v, want the steer m-steer of run-1, writer_gone", dropped)
					}
				}
				// What was stored stays as its version wrote it.
				if got, want := string(after[3].Data), string(entries[3].Data); got != want {
					t.Errorf("the stored message_queued reads %s, want %s", got, want)
				}
			})
		}
	}
}
