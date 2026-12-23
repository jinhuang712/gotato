package compaction_test

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/core/ref"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

// stopInACall leaves a Run open on the call c1, which had started, as a writer
// that is killed does, and opens the Session with another writer.
func (f *fixture) stopInACall() {
	f.t.Helper()
	open := core.Header{RunID: "r1", Time: f.base}
	f.write(core.RunStarted{Header: open})
	f.user("r1", "Refund order O-1.", 1)
	reply := models.Message{ID: "reply-1", RunID: "r1", Role: models.RoleAssistant, StopReason: models.StopReasonToolCalls,
		ToolCalls: []models.ToolCall{{ID: "c1", ToolID: "payments.refund", Arguments: []byte(`{"order":"O-1"}`)}}}
	if err := f.writer.Append(reply); err != nil {
		f.t.Fatal(err)
	}
	f.write(core.ReplyEnded{Header: open, Message: reply, StopReason: reply.StopReason, ToolCalls: 1})
	f.write(core.ToolStarted{Header: open, MessageID: reply.ID, CallID: "c1", ToolID: "payments.refund"})
	if err := f.writer.Flush(f.ctx); err != nil {
		f.t.Fatal(err)
	}
	writer, err := store.OpenWriter(f.ctx, f.store, f.rec.ID(), "instance-b")
	if err != nil {
		f.t.Fatal(err)
	}
	f.writer, f.rec = writer, writer.Record()
}

func (f *fixture) write(event core.Event) {
	f.t.Helper()
	if _, err := f.writer.Write(f.ctx, []core.Event{event}); err != nil {
		f.t.Fatal(err)
	}
}

// A Segment names the results it closed over, and the answer a Session gives
// to a call whose writer stopped is one of them: the model reads it back.
func TestTheAnswerOfACallThatAStopCutReadsBackFromASegment(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.stopInACall()
	if read, live := f.reload().Messages(), f.rec.Messages(); !reflect.DeepEqual(read, live) {
		t.Fatalf("a load reads %+v\nwant what the new writer holds: %+v", read, live)
	}
	f.user("r2", "Is the refund done?", 10)
	f.reply("r2", "I do not know yet.", 11)
	mustCompact(t, f.rec, compaction.Compactor{}, compaction.CompactConfig{KeepMessages: 1})
	if err := f.writer.Flush(f.ctx); err != nil {
		t.Fatal(err)
	}
	segments := f.rec.Segments()
	names := func(m models.Message) bool { return strings.Contains(models.TextOf(m), "[result:c1]") }
	if len(segments) != 1 || !slices.ContainsFunc(segments[0].Messages, names) {
		t.Fatalf("segments = %+v, want one that names the result of c1", segments)
	}
	originals := compaction.OriginalsOf(f.rec, f.store)
	answer, err := originals.Ref(f.ctx, ref.Result("c1"))
	if err != nil || !strings.Contains(models.TextOf(answer), record.StoppedToolResult) {
		t.Fatalf("result:c1 reads %+v, %v; want the answer the Session gave", answer, err)
	}
	messages, complete, err := originals.Segment(f.ctx, segments[0].Number)
	if err != nil || !complete {
		t.Fatalf("segment: complete = %v, err = %v", complete, err)
	}
	answers := func(m models.Message) bool { return m.ToolResult != nil && m.ToolResult.CallID == "c1" }
	if !slices.ContainsFunc(messages, answers) {
		t.Errorf("the Segment's Messages leave out the answer of c1: %+v", messages)
	}
}
