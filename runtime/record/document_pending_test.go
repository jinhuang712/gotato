package record_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/journaltest"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

// noticeQueued is the Event of a service's notice that begins to wait.
func noticeQueued(id string) core.Event {
	return core.NoticeQueued{Header: journaltest.Header(), Message: models.Message{
		ID: models.MessageID(id), Role: models.RoleNotice,
		Parts:  []models.ContentPart{{Kind: models.ContentKindText, Text: "text of " + id}},
		Notice: &models.NoticeInfo{Kind: "deploy", Source: models.NoticeSourceService},
	}}
}

// write writes events as a live Session does, and returns them numbered.
func write(t *testing.T, j core.Journal, events ...core.Event) []core.Event {
	t.Helper()
	written, err := j.Write(t.Context(), events)
	if err != nil {
		t.Fatal(err)
	}
	return written
}

// leaveOpen writes a Run that does not end and a notice that waits.
func leaveOpen(t *testing.T, j core.Journal) {
	t.Helper()
	write(t, j, core.RunStarted{Header: core.NewHeader("", "run-open", 0)}, noticeQueued("n1"))
}

// waiting lists the IDs of the notices that wait in rec, in order.
func waiting(rec *record.Record) []models.MessageID {
	var ids []models.MessageID
	for _, notice := range rec.PendingNotices() {
		ids = append(ids, notice.Message.ID)
	}
	return ids
}

// compactedOpen is a Record loaded from a Checkpoint written while a Run went
// and a notice waited: it has read no Event of either.
func compactedOpen(t *testing.T) *record.Record {
	t.Helper()
	st := store.NewMemoryStore()
	writer, err := store.CreateWriter(t.Context(), st, record.New(record.WithID("source")), "instance-a")
	if err != nil {
		t.Fatal(err)
	}
	leaveOpen(t, writer)
	if _, err := writer.Record().CloseSegment(core.CompactionWhyOnDemand, rendered(0, "one", "two"), nil, nil); err != nil {
		t.Fatal(err)
	}
	if err := writer.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	rec, err := store.Open(t.Context(), st, "source")
	if err != nil {
		t.Fatal(err)
	}
	return rec
}

// The Run that goes and the notices that wait are state: a Document holds them
// also when no Event it holds tells of them. The Record made of it is held by
// nobody, and has an epoch of its own.
func TestADocumentHoldsTheOpenRunAndTheNoticesThatWait(t *testing.T) {
	t.Parallel()
	kept, evicted := record.New(), record.New(record.WithEventLimit(1))
	for _, rec := range []*record.Record{kept, evicted} {
		leaveOpen(t, rec)
		write(t, rec, core.TurnStarted{Header: journaltest.Header()})
	}
	for name, source := range map[string]*record.Record{
		"with its Events": kept, "with its Events evicted": evicted, "from a Checkpoint": compactedOpen(t),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			back := throughJSON(t, source)
			if got := back.Snapshot().Running; got != "run-open" {
				t.Errorf("the open Run = %q, want run-open", got)
			}
			if got := back.PendingNotices(); len(got) != 1 || got[0].Number != source.PendingNotices()[0].Number || models.TextOf(got[0].Message) != "text of n1" {
				t.Errorf("the notices that wait = %+v, want n1 as it was queued", got)
			}
			if got, want := back.Info().Runs, source.Info().Runs; got != want {
				t.Errorf("counts %d Runs, its source %d", got, want)
			}
			if back.Claim() != (record.Claim{}) || back.RecordEpoch() == source.RecordEpoch() {
				t.Errorf("took over the Claim %+v and the epoch %q of its source", back.Claim(), back.RecordEpoch())
			}
			write(t, back, core.RunEnded{Header: core.NewHeader("", "run-open", 0), Status: core.RunStatusCompleted})
			if doc := back.Snapshot(); doc.Running != "" || back.Info().Runs != source.Info().Runs {
				t.Errorf("after its end the Run %q is open, and %d Runs are counted", doc.Running, back.Info().Runs)
			}
		})
	}
}

// A Document of an idle Record is written as it always was, and one of an
// earlier version says nothing of a Run or a notice: its Events are what
// happened, and no state is guessed from them.
func TestADocumentWithNothingOpenStaysIdle(t *testing.T) {
	t.Parallel()
	data, err := json.Marshal(record.New().Snapshot())
	if err != nil {
		t.Fatal(err)
	}
	if text := string(data); strings.Contains(text, `"running"`) || strings.Contains(text, `"notices"`) {
		t.Errorf("an idle Record is written as %s", text)
	}
	source := record.New()
	leaveOpen(t, source)
	earlier := source.Snapshot()
	earlier.Running, earlier.Notices = "", nil
	back, err := record.FromDocument(earlier)
	if err != nil {
		t.Fatal(err)
	}
	if doc := back.Snapshot(); doc.Running != "" || len(doc.Notices) != 0 {
		t.Errorf("guessed the Run %q and the notices %+v", doc.Running, doc.Notices)
	}
}

// A notice is committed by its number, so an Event of the new Record never
// takes the number of a notice that waits, also when the Document holds no
// Event.
func TestANoticeOfADocumentKeepsItsNumberToItself(t *testing.T) {
	t.Parallel()
	back := throughJSON(t, compactedOpen(t))
	old := back.PendingNotices()
	for range 5 {
		write(t, back, noticeQueued("later"))
	}
	if len(old) != 1 {
		t.Fatalf("the notices that wait = %+v, want n1", old)
	}
	write(t, back, core.NoticeCommitted{Header: journaltest.Header(), Message: old[0].Message, Queued: old[0].Number})
	if got := waiting(back); len(got) != 5 || slices.Contains(got, "n1") {
		t.Errorf("after n1 is committed %v wait, want the 5 later ones", got)
	}
}

// A Record made of a Document starts a log of its own when it is stored. The
// notices that wait are queued again in it, under its own numbers, so a load
// finds them. The Run went in another log: the new one neither starts nor ends
// it, and the live Record says what the log does.
func TestStoringARecordOfADocumentQueuesItsNoticesAgain(t *testing.T) {
	t.Parallel()
	source := compactedOpen(t)
	write(t, source, noticeQueued("n2"))
	for name, st := range segmentStores(t) {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			writer, err := store.CreateWriter(ctx, st, throughJSON(t, source), "instance-b", store.WithIdle())
			if err != nil {
				t.Fatal(err)
			}
			want := []core.EventKind{
				core.EventKindSessionCreated, core.EventKindSegmentClosed, core.EventKindNoticeQueued, core.EventKindNoticeQueued,
				core.EventKindSessionClaimed, core.EventKindSessionReleased,
			}
			if got := journaltest.StoredKinds(t, st, "source", 0); !slices.Equal(got, want) {
				t.Fatalf("the new log holds %v, want %v", got, want)
			}
			stored, err := store.Open(ctx, st, "source")
			if err != nil {
				t.Fatal(err)
			}
			for from, rec := range map[string]*record.Record{"live": writer.Record(), "stored": stored} {
				got := rec.PendingNotices()
				if !slices.Equal(waiting(rec), []models.MessageID{"n1", "n2"}) || got[0].Number != 3 || got[1].Number != 4 {
					t.Errorf("%s: the notices that wait = %+v, want n1 and n2 as Entries 3 and 4", from, got)
				}
				if _, busy := rec.Holder(); busy || rec.Snapshot().Running != "" {
					t.Errorf("%s: busy %v with the Run %q, want idle", from, busy, rec.Snapshot().Running)
				}
			}

			next, err := store.OpenWriter(ctx, st, "source", "instance-c")
			if err != nil {
				t.Fatal(err)
			}
			first := next.Record().PendingNotices()
			if len(first) == 0 {
				t.Fatal("no notice waits for the next writer")
			}
			write(t, next, core.NoticeCommitted{Header: journaltest.Header(), Message: first[0].Message, Queued: first[0].Number})
			if stored, err = store.Open(ctx, st, "source"); err != nil {
				t.Fatal(err)
			}
			if got := waiting(stored); !slices.Equal(got, []models.MessageID{"n2"}) {
				t.Errorf("after n1 is committed %v wait, want n2", got)
			}
		})
	}
}

// A Document and the Record made of it share nothing with each other or with
// the source: a change of a notice in one is not seen in another.
func TestTheNoticesOfADocumentAreCopies(t *testing.T) {
	t.Parallel()
	source := record.New()
	leaveOpen(t, source)
	doc := source.Snapshot()
	back, err := record.FromDocument(doc)
	if err != nil {
		t.Fatal(err)
	}
	doc.Notices[0].Message.Parts[0].Text = "changed"
	doc.Notices[0].Message.Notice.Kind = "changed"
	for name, rec := range map[string]*record.Record{"the source": source, "the Record made of it": back} {
		notice := rec.PendingNotices()[0].Message
		if models.TextOf(notice) != "text of n1" || notice.Notice.Kind != "deploy" {
			t.Errorf("a change of the Document changed %s: %+v", name, notice)
		}
	}
}

// Storing a Record of a Document makes the Run that was open history: it is
// still counted, the Runs that ended keep their records, and neither the live
// Record nor a load says that it goes, whether or not the Document held its
// Run record.
func TestStoringARecordOfADocumentCountsItsOpenRunAsHistory(t *testing.T) {
	t.Parallel()
	held := record.New(record.WithID("source"))
	done := core.NewHeader("", "run-done", 0)
	write(t, held, core.RunStarted{Header: done}, core.RunEnded{Header: done, Status: core.RunStatusCompleted})
	leaveOpen(t, held)
	for name, c := range map[string]struct {
		source  *record.Record
		records int
		ended   []record.RunInfo
	}{
		"with its Run record":    {held, 2, held.Runs()[:1]},
		"without its Run record": {compactedOpen(t), 0, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			back := throughJSON(t, c.source)
			if got := back.Snapshot(); got.Running != "run-open" || len(got.Runs) != c.records {
				t.Fatalf("before it is stored the Run %q is open with the records %+v, want run-open and %d records", got.Running, got.Runs, c.records)
			}
			st := store.NewMemoryStore()
			writer, err := store.CreateWriter(t.Context(), st, back, "instance-b", store.WithIdle())
			if err != nil {
				t.Fatal(err)
			}
			if got := writer.Record().Runs(); !slices.Equal(got, c.ended) {
				t.Errorf("the live Record holds the Runs %+v, want those that ended, %+v", got, c.ended)
			}
			stored, err := store.Open(t.Context(), st, "source")
			if err != nil {
				t.Fatal(err)
			}
			for from, rec := range map[string]*record.Record{"live": writer.Record(), "stored": stored} {
				goes := slices.ContainsFunc(rec.Runs(), func(run record.RunInfo) bool { return run.Status == core.RunStatusRunning })
				if goes || rec.Snapshot().Running != "" {
					t.Errorf("%s: says that a Run goes: %+v", from, rec.Runs())
				}
				if got, want := rec.Info().Runs, c.source.Info().Runs; got != want {
					t.Errorf("%s: counts %d Runs, want %d", from, got, want)
				}
			}
		})
	}
}

// A Record of this process that is stored while its own Run goes keeps that Run
// open, and its end finds the record of its start.
func TestStoringARecordKeepsItsOwnRunOpen(t *testing.T) {
	t.Parallel()
	rec := record.New()
	run := core.NewHeader("", "run-live", 0)
	write(t, rec, core.RunStarted{Header: run, RequestID: "request-1"})
	started := rec.Runs()[0].StartedAt
	st := store.NewMemoryStore()
	writer, err := store.CreateWriter(t.Context(), st, rec, "instance-a")
	if err != nil {
		t.Fatal(err)
	}
	if got := rec.Snapshot().Running; got != "run-live" {
		t.Errorf("once it is stored the open Run = %q, want run-live", got)
	}
	write(t, writer, core.RunEnded{Header: run, Status: core.RunStatusCompleted})
	runs := rec.Runs()
	if len(runs) != 1 || runs[0].Status != core.RunStatusCompleted || started.IsZero() || !runs[0].StartedAt.Equal(started) || runs[0].RequestID != "request-1" {
		t.Errorf("the Runs = %+v, want run-live completed, started at %v for request-1", runs, started)
	}
	stored, err := store.Open(t.Context(), st, rec.ID())
	if err != nil {
		t.Fatal(err)
	}
	for from, r := range map[string]*record.Record{"live": rec, "stored": stored} {
		if got := r.Snapshot(); got.Running != "" || r.Info().Runs != 1 {
			t.Errorf("%s: after its end the Run %q is open, and %d Runs are counted, want none open and 1", from, got.Running, r.Info().Runs)
		}
	}
}

// A Run begun after import belongs to this Record. Only the imported Run
// becomes history when the log starts.
func TestStoringAnImportKeepsTheNewRunAloneOpen(t *testing.T) {
	t.Parallel()
	source := record.New()
	leaveOpen(t, source)
	rec := throughJSON(t, source)
	write(t, rec, core.RunStarted{Header: core.NewHeader("", "new", 0)})
	if _, err := store.CreateWriter(t.Context(), store.NewMemoryStore(), rec, "here"); err != nil {
		t.Fatal(err)
	}
	if got := rec.Snapshot(); got.Running != "new" || got.EarlierRuns != 1 || len(got.Runs) != 1 || got.Runs[0].RunID != "new" {
		t.Errorf("open = %q, history = %d, runs = %+v", got.Running, got.EarlierRuns, got.Runs)
	}
}
