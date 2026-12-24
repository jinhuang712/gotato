package compaction_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

// forked is a stored fork by reference of f's Record, which a test fills on.
func (f *fixture) forked() *fixture {
	f.t.Helper()
	child := *f
	child.rec = record.Fork(f.reload(), record.WithID("child"))
	writer, err := store.CreateWriter(f.ctx, f.store, child.rec, "instance-a")
	if err != nil {
		f.t.Fatal(err)
	}
	child.writer = writer
	return &child
}

// readRef is what read_result returns for a ref, with the text of its error.
func (f *fixture) readRef(name string) string {
	f.t.Helper()
	out, err := readResult(f.t, resultToolOf(f.rec, f.store, 0), fmt.Sprintf(`{"ref":%q}`, name))
	if err != nil {
		return err.Error()
	}
	return out
}

// readWith is what read_segment returns for its arguments.
func (f *fixture) readWith(arguments string) string {
	f.t.Helper()
	out, err := readSegment(f.t, segmentToolOf(f.rec, f.store, 0), arguments)
	if err != nil {
		return err.Error()
	}
	return out
}

// payments commits a question, a call with its result, and an answer.
func payments(f *fixture) {
	f.user("r1", "Some charges in last night's batch failed. Why?", 1)
	f.calls("r1", "let me look", 2, nil, `c1 payments.get_batch {"batch_id":"B-1"}`)
	f.reply("r1", "3 of 412 failed.", 5)
}

// expectAll reports each of want that out lacks.
func expectAll(t *testing.T, name, out string, want ...string) {
	t.Helper()
	for _, part := range want {
		if !strings.Contains(out, part) {
			t.Errorf("%s lacks %q:\n%s", name, part, out)
		}
	}
}

// A Segment that a fork closes over the Messages it inherited reads back with
// them, a search finds them, and each ref names what the Segment shows for it.
func TestAForkReadsBackTheInheritedMessagesItCloses(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	payments(f)
	f = f.forked()
	f.user("r2", "Retry O-1", 40)
	f.calls("r2", "", 40, nil, `c3 payments.retry {"order":"O-1"}`)
	f.reply("r2", "O-1 went through.", 41)
	f.user("r3", "thanks", 50)
	mustCompact(t, f.rec, compaction.Compactor{}, compaction.CompactConfig{KeepMessages: 1})

	expectAll(t, "the Segment", dump(f.rec.Segments()[0].Messages), "result:c1", "ref msg:m01")
	whole := f.readWith(`{"segment":1}`)
	expectAll(t, "read_segment", whole, "Some charges in last night's batch", "TOOLRESULT-c1", "O-1 went through.")
	if strings.Contains(whole, "were removed") {
		t.Errorf("nothing was removed:\n%s", whole)
	}
	expectAll(t, "a search", f.readWith(`{"find":"charges"}`), "msg:m01")
	expectAll(t, "calls:1.1", f.readRef("calls:1.1"), "payments.get_batch")
	expectAll(t, "calls:1.2", f.readRef("calls:1.2"), "payments.retry")
	expectAll(t, "result:c1", f.readRef("result:c1"), "TOOLRESULT-c1")
	expectAll(t, "msg:m01", f.readRef("msg:m01"), "Some charges in last night's batch")
}

// The first Entry of a fork holds all it inherited, and two Segments may close
// it in two parts: each reads back its own part.
func TestTwoSegmentsShareTheInheritedMessages(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	payments(f)
	f.user("r2", "Retry O-1", 40)
	f.calls("r2", "", 40, nil, `c3 payments.retry {"order":"O-1"}`)
	f = f.forked()
	mustCompact(t, f.rec, compaction.Compactor{}, compaction.CompactConfig{KeepMessages: 3})
	f.reply("r3", "O-1 went through.", 41)
	f.user("r3", "thanks", 50)
	mustCompact(t, f.rec, compaction.Compactor{}, compaction.CompactConfig{KeepMessages: 1})
	f.rec = f.reload()

	first, second := f.readWith(`{"segment":1}`), f.readWith(`{"segment":2}`)
	expectAll(t, "segment 1", first, "Some charges", "3 of 412 failed.")
	expectAll(t, "segment 2", second, "Retry O-1", "TOOLRESULT-c3", "O-1 went through.")
	if strings.Contains(first, "Retry O-1") || strings.Contains(second, "Some charges") || strings.Contains(first+second, "removed") {
		t.Errorf("a Segment reads more or less than it closed:\n%s\n%s", first, second)
	}
	expectAll(t, "calls:2.1", f.readRef("calls:2.1"), "payments.retry")
}

// A closed Message that no Entry is known to hold makes the Segment
// incomplete, and the model is told so.
func TestASegmentOfAMessageWithNoEntrySaysThatSomeAreMissing(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.rec = record.New(record.WithID("seeded"), record.WithMessages(models.UserMessage("a question with no ID")))
	writer, err := store.CreateWriter(f.ctx, f.store, f.rec, "instance-a")
	if err != nil {
		t.Fatal(err)
	}
	f.writer = writer
	f.reply("r1", "an answer", 1)
	f.user("r2", "thanks", 2)
	mustCompact(t, f.rec, compaction.Compactor{}, compaction.CompactConfig{KeepMessages: 1})
	expectAll(t, "read_segment", f.readWith(`{"segment":1}`), "Some of this segment's messages were removed", "an answer")
}
