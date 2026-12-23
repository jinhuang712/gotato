package record_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/internal/journaltest"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/runtime/store"
)

func TestLoadRejectsFutureSchema(t *testing.T) {
	t.Parallel()
	_, err := record.FromDocument(record.Document{ID: "x", SchemaVersion: record.SchemaVersion + 1})
	if !models.IsCode(err, models.CodeNotSupported) {
		t.Fatalf("err = %v", err)
	}
}

func TestLoadNormalizesAnOverfullDocument(t *testing.T) {
	t.Parallel()
	var events []core.Event
	for i := 1; i <= record.DefaultEventLimit+2; i++ {
		events = append(events, core.TurnStarted{Number: uint64(i), Turn: models.TurnNumber(i)})
	}
	doc := record.Document{ID: "x", SchemaVersion: record.SchemaVersion, Events: events}
	s, err := record.FromDocument(doc)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Write(context.Background(), []core.Event{core.TurnEnded{Header: journaltest.Header()}}); err != nil {
		t.Fatal(err)
	}
	got := s.Events()
	if len(got) != record.DefaultEventLimit || got[0].Head().Turn != 4 || got[len(got)-1].Kind() != core.EventKindTurnEnded {
		t.Fatalf("events = %+v", got)
	}
}

// A Document holds typed Events and reads them back by their kind; an Event of
// a kind this version does not know, such as one a later version adds, is
// dropped, not an error.
func TestDocumentRoundTripsTypedEvents(t *testing.T) {
	t.Parallel()
	s := record.New()
	if _, err := s.Write(context.Background(), []core.Event{core.RunStarted{Header: core.NewHeader("", "run-1", 0)}, core.TurnStarted{Header: journaltest.Header()}}); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(s.Snapshot())
	if err != nil {
		t.Fatal(err)
	}
	var doc record.Document
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	if kinds := testkit.KindsOf(doc.Events); len(kinds) != 2 || kinds[0] != core.EventKindRunStarted || kinds[1] != core.EventKindTurnStarted {
		t.Fatalf("document events = %v", kinds)
	}
	withFuture := []byte(`{"id":"x","schema_version":1,"events":[{"kind":"from_the_future"},{"kind":"turn_started","time":"2026-10-17T12:00:00Z"}]}`)
	var future record.Document
	if err := json.Unmarshal(withFuture, &future); err != nil {
		t.Fatal(err)
	}
	if kinds := testkit.KindsOf(future.Events); len(kinds) != 1 || kinds[0] != core.EventKindTurnStarted {
		t.Fatalf("future document events = %v", kinds)
	}
}

func runMessage(id, role, text string, runID models.RunID) models.Message {
	message := idMessage(id, role, text)
	message.RunID = runID
	return message
}

func runIDs(messages []models.Message) []models.RunID {
	out := make([]models.RunID, len(messages))
	for i, message := range messages {
		out[i] = message.RunID
	}
	return out
}

func sameRunIDs(t *testing.T, label string, got []models.Message, want ...models.RunID) {
	t.Helper()
	have := runIDs(got)
	if len(have) != len(want) {
		t.Fatalf("%s: RunIDs %v, want %v", label, have, want)
	}
	for i := range want {
		if have[i] != want[i] {
			t.Fatalf("%s: RunIDs %v, want %v", label, have, want)
		}
	}
}

// A RunID survives the log (both stores), a Checkpoint's tail, a Segment's
// rendered Messages, a reload, a Fork and a Document round trip; a Message
// with none comes back with none.
func TestRunIDSurvivesTheRecord(t *testing.T) {
	t.Parallel()
	for name, st := range segmentStores(t) {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			writer, err := store.CreateWriter(ctx, st, record.New(record.WithID("run-1")), "instance-a")
			if err != nil {
				t.Fatal(err)
			}
			rec := writer.Record()
			journaltest.Commit(t, writer, runMessage("u1", "user", "one", "run-a"))
			journaltest.Commit(t, writer, runMessage("a1", "assistant", "ok one", "run-a"))
			journaltest.Commit(t, writer, runMessage("u2", "user", "two", "run-b"))
			journaltest.Commit(t, writer, idMessage("a2", "assistant", "ok two")) // outside a Run
			reloaded, err := store.Open(ctx, st, "run-1")
			if err != nil {
				t.Fatal(err)
			}
			sameRunIDs(t, "reload", reloaded.Messages(), "run-a", "run-a", "run-b", "")

			rendered := rendered(0, "first", "reply")
			rendered.Messages[0].RunID, rendered.Messages[1].RunID = "run-a", "run-a"
			if _, err := rec.CloseWithoutCheckpoint(rendered); err != nil {
				t.Fatal(err)
			}
			if err := rec.CheckpointSegments(core.CompactionWhyOnDemand, []int{1}, rec.Tail()[2:], nil); err != nil {
				t.Fatal(err)
			}
			if err := writer.Flush(ctx); err != nil {
				t.Fatal(err)
			}
			sameRunIDs(t, "checkpointed", rec.Messages(), "run-a", "run-a", "run-b", "")
			reopened, err := store.Open(ctx, st, "run-1")
			if err != nil {
				t.Fatal(err)
			}
			sameRunIDs(t, "reopened", reopened.Messages(), "run-a", "run-a", "run-b", "")
			sameRunIDs(t, "reopened Segment", reopened.Segments()[0].Messages, "run-a", "run-a")

			child := record.Fork(reopened, record.WithID("run-child"))
			sameRunIDs(t, "fork", child.Messages(), "run-a", "run-a", "run-b", "")
			sameRunIDs(t, "fork Segment", child.Segments()[0].Messages, "run-a", "run-a")
			childWriter, err := store.CreateWriter(ctx, st, child, "instance-a")
			if err != nil {
				t.Fatal(err)
			}
			_ = childWriter
			stored, err := store.Open(ctx, st, "run-child")
			if err != nil {
				t.Fatal(err)
			}
			sameRunIDs(t, "stored fork", stored.Messages(), "run-a", "run-a", "run-b", "")

			data, err := json.Marshal(reopened.Snapshot())
			if err != nil {
				t.Fatal(err)
			}
			var doc record.Document
			if err := json.Unmarshal(data, &doc); err != nil {
				t.Fatal(err)
			}
			back, err := record.FromDocument(doc)
			if err != nil {
				t.Fatal(err)
			}
			sameRunIDs(t, "document", back.Messages(), "run-a", "run-a", "run-b", "")
		})
	}
}

// A Message written before RunID existed has none, and loads without error.
func TestMessageWithoutRunIDLoadsEmpty(t *testing.T) {
	t.Parallel()
	var message models.Message
	if err := json.Unmarshal([]byte(`{"id":"m1","role":"user","parts":[{"kind":"text","text":"old"}]}`), &message); err != nil {
		t.Fatal(err)
	}
	if message.RunID != "" {
		t.Fatalf("RunID = %q, want empty", message.RunID)
	}
	if data, _ := json.Marshal(message); strings.Contains(string(data), "run_id") {
		t.Fatalf("an empty RunID is written: %s", data)
	}
}

// The reply a crash cut off is rebuilt from its kept parts, with the Run
// that wrote them.
func TestCutOffReplyRebuiltFromPartsKeepsItsRun(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := store.NewMemoryStore()
	writer, err := store.CreateWriter(ctx, st, record.New(record.WithID("run-cut")), "instance-a")
	if err != nil {
		t.Fatal(err)
	}
	header := core.NewHeader("run-cut", "run-x", 1)
	if _, err := writer.Write(ctx, []core.Event{core.ReplyPartKept{Header: header, MessageID: "partial", Text: "half a reply"}}); err != nil {
		t.Fatal(err)
	}
	if err := writer.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	view, err := store.View(ctx, st, "run-cut")
	if err != nil {
		t.Fatal(err)
	}
	messages := view.Messages()
	if len(messages) != 1 || messages[0].StopReason != models.StopReasonCutOff || messages[0].RunID != "run-x" {
		t.Fatalf("rebuilt Messages = %+v, want one cut-off reply of run-x", messages)
	}
	// A fork of a Session that is streaming holds the reply as far as it got,
	// and the model is sent it: a Cut-off reply is sent with its notice alone.
	forked := record.Fork(view).Messages()
	if sent := core.ForModel(forked); len(forked) != 2 || len(sent) != 2 || models.TextOf(sent[0]) != "half a reply" {
		t.Fatalf("the fork holds %+v, of which the model is sent %+v; want the cut-off reply and its notice", forked, sent)
	}
}

// A Record made from a Document goes on where the Document's Events stop, and
// counts the Runs from before the Checkpoint its source was loaded from.
func TestARecordFromADocumentGoesOnWhereItStopped(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	st := store.NewMemoryStore()
	writer, err := store.CreateWriter(ctx, st, record.New(record.WithID("doc")), "instance-a")
	if err != nil {
		t.Fatal(err)
	}
	run := core.NewHeader("", "run-1", 0)
	if _, err := writer.Write(ctx, []core.Event{core.RunStarted{Header: run}, core.RunEnded{Header: run, Status: core.RunStatusCompleted}}); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Record().CloseSegment(core.CompactionWhyOnDemand, rendered(0, "one", "two"), nil, nil); err != nil {
		t.Fatal(err)
	}
	if err := writer.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	source, err := store.Open(ctx, st, "doc")
	if err != nil {
		t.Fatal(err)
	}
	written, err := source.Write(ctx, []core.Event{core.TurnStarted{Header: journaltest.Header()}})
	if err != nil {
		t.Fatal(err)
	}
	back, err := record.FromDocument(source.Snapshot())
	if err != nil {
		t.Fatal(err)
	}
	if got, want := back.Info().Runs, source.Info().Runs; got != want || want != 1 {
		t.Errorf("the Record from the Document counts %d Runs, its source %d", got, want)
	}
	last := written[0].Head().Number
	next, err := back.Write(ctx, []core.Event{core.TurnEnded{Header: journaltest.Header()}})
	if err != nil {
		t.Fatal(err)
	}
	if got := next[0].Head().Number; got != last+1 {
		t.Errorf("the next Event has the number %d, want %d", got, last+1)
	}
	if after, err := back.EventsAfter(ctx, last, 0); err != nil || len(after) != 1 {
		t.Errorf("EventsAfter(%d) = %v, %v, want the new Event", last, after, err)
	}
}
