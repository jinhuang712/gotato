package compaction_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

// over is a fixture that goes on with rec, which it stores.
func over(t *testing.T, rec *record.Record) *fixture {
	t.Helper()
	f := newFixture(t)
	f.rec = rec
	writer, err := store.CreateWriter(f.ctx, f.store, rec, "instance-a")
	if err != nil {
		t.Fatal(err)
	}
	f.writer = writer
	return f
}

// history is what a caller starts a Session with: Messages that have no ID.
func history() []models.Message {
	return []models.Message{models.UserMessage("the question about charges"), models.AssistantMessage("three failed")}
}

// The Messages a Record starts with are its own in whichever way it was made:
// the Segment that closes them reads back with them, and a search finds them
// under a ref that reads them.
func TestTheMessagesARecordStartsWithReadBack(t *testing.T) {
	t.Parallel()
	started := record.New(record.WithID("started"), record.WithMessages(history()...))
	imported, err := record.FromDocument(record.Document{ID: "imported", Messages: history()})
	if err != nil {
		t.Fatal(err)
	}
	for name, rec := range map[string]*record.Record{
		"a new Record":    started,
		"a fork":          record.Fork(started, record.WithID("forked")),
		"from a Document": imported,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := over(t, rec)
			f.user("r2", "thanks", 2)
			mustCompact(t, f.rec, compaction.Compactor{}, compaction.CompactConfig{KeepMessages: 1})

			whole := f.readWith(`{"segment":1}`)
			expectAll(t, "read_segment", whole, "the question about charges", "three failed")
			if strings.Contains(whole, "were removed") {
				t.Errorf("nothing was removed:\n%s", whole)
			}
			id := string(rec.Compactions()[0].FromMessageID)
			expectAll(t, "a search", f.readWith(`{"find":"charges"}`), "msg:"+id)
			expectAll(t, "msg:"+id, f.readRef("msg:"+id), "the question about charges")
		})
	}
}

// storedWithoutIDs is a fixture over a Record as an earlier version stored it:
// the Messages in its first Entry have no ID.
func storedWithoutIDs(t *testing.T) *fixture {
	t.Helper()
	f := over(t, record.New(record.WithID("older"), record.WithMessages(history()...)))
	loaded, err := f.store.Load(f.ctx, "older")
	if err != nil {
		t.Fatal(err)
	}
	event, err := loaded.Entries[0].Event("older")
	if err != nil {
		t.Fatal(err)
	}
	created, _ := event.(core.SessionCreated)
	created.Messages, created.Tail = history(), nil
	if loaded.Entries[0].Data, err = json.Marshal(created); err != nil {
		t.Fatal(err)
	}
	f.store = store.NewMemoryStore()
	if err := f.store.Create(f.ctx, "older", loaded.Entries, loaded.Header); err != nil {
		t.Fatal(err)
	}
	if f.writer, err = store.OpenWriter(f.ctx, f.store, "older", "instance-b"); err != nil {
		t.Fatal(err)
	}
	f.rec = f.writer.Record()
	return f
}

// A Record whose first Entry holds Messages with no ID stays readable. A
// Segment over them cannot say where they are, so it reads back with the
// Messages that have an ID and tells the model that some are missing.
func TestASegmentOverStoredMessagesWithNoIDSaysThatSomeAreMissing(t *testing.T) {
	t.Parallel()
	f := storedWithoutIDs(t)
	if tail := f.rec.Tail(); len(tail) != 2 || tail[0].ID != "" {
		t.Fatalf("the Record reads as %+v, want the two Messages as they were stored", tail)
	}
	f.reply("r1", "an answer", 1)
	f.user("r2", "thanks", 2)
	mustCompact(t, f.rec, compaction.Compactor{}, compaction.CompactConfig{KeepMessages: 1})
	expectAll(t, "read_segment", f.readWith(`{"segment":1}`), "Some of this segment's messages were removed", "an answer")
}

// What a Document's Segments closed is in the log of the Record it was made
// from. The Record made of it has a log of its own, and its Entries at the same
// numbers are not read for them.
func TestASegmentOfADocumentReadsNoMessagesOfTheNewLog(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	payments(f)
	f.user("r2", "thanks", 6)
	mustCompact(t, f.rec, compaction.Compactor{}, compaction.CompactConfig{KeepMessages: 1})
	whole := f.rec.Snapshot()
	unnamed := f.rec.Snapshot()
	unnamed.RecordEpoch = "" // As a Document of an earlier version.
	for name, doc := range map[string]record.Document{"a Document": whole, "a Document with no epoch": unnamed} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			doc.ID = "copy"
			rec, err := record.FromDocument(doc)
			if err != nil {
				t.Fatal(err)
			}
			g := over(t, rec)
			g.n = 100 // Its Messages have IDs of their own.
			for range 8 {
				g.user("r3", "NEW", 10)
			}
			out := g.readWith(`{"segment":1}`)
			if strings.Contains(out, "NEW") || !strings.Contains(out, "were removed from the Record") {
				t.Errorf("read_segment reads the Entries of another log:\n%s", out)
			}
		})
	}
}
