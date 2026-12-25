package compaction_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
	"github.com/jinhuang712/gotato/runtime/record"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/journaltest"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/runtime/store"
)

// faultyStore is a SegmentStore whose batch writes fail, for the test: the
// reads and the Events are the Record's, so what is checked afterwards is that
// the failed write changed nothing.
type faultyStore struct {
	compaction.SegmentStore

	closeFails, mergeFails bool
}

func (f faultyStore) CloseSegment(why core.CompactionWhy, segment core.Segment, tail []models.Message, compaction *core.Compaction) (core.Segment, error) {
	if f.closeFails {
		return core.Segment{}, models.ErrorOf(models.CodeStoreFailure, "disk gone")
	}
	return f.SegmentStore.CloseSegment(why, segment, tail, compaction)
}

func (f faultyStore) MergeSegments(why core.CompactionWhy, merged core.Segment, replaces []int, tail []models.Message, compaction *core.Compaction) (core.Segment, error) {
	if f.mergeFails {
		return core.Segment{}, models.ErrorOf(models.CodeStoreFailure, "disk gone")
	}
	return f.SegmentStore.MergeSegments(why, merged, replaces, tail, compaction)
}

func conversation(t *testing.T) *record.Record {
	t.Helper()
	rec := record.New(record.WithID("faulty"))
	for i, text := range []string{"u1", "a1", "u2", "a2"} {
		m := models.UserMessage(text)
		if i%2 == 1 {
			m = models.AssistantMessage(text)
		}
		m.ID = models.MessageID("m" + text)
		if err := rec.Append(m); err != nil {
			t.Fatal(err)
		}
	}
	// Store the Record, so that it keeps its Events as a stored Record does.
	if _, err := store.CreateWriter(context.Background(), store.NewMemoryStore(), rec, "instance-a"); err != nil {
		t.Fatal(err)
	}
	return rec
}

// A compaction whose write fails is dropped: an Event says so, the error
// reaches an on-demand caller, and the Record is as it was.
func TestACompactionWhoseWriteFailsIsDropped(t *testing.T) {
	t.Parallel()
	rec := conversation(t)
	_, err := compaction.Compact(context.Background(), faultyStore{SegmentStore: rec, closeFails: true}, compaction.Compactor{}, compaction.CompactConfig{KeepMessages: 2})
	if !models.IsCode(err, models.CodeStoreFailure) {
		t.Fatalf("err = %v", err)
	}
	if rec.Len() != 4 || len(rec.Segments()) != 0 || len(rec.Compactions()) != 0 {
		t.Fatalf("the dropped compaction changed the Record: %d Messages, %d Segments, %d Compactions", rec.Len(), len(rec.Segments()), len(rec.Compactions()))
	}
	var kinds []core.EventKind
	var failed core.CompactionFailed
	for _, event := range rec.Events() {
		kinds = append(kinds, event.Kind())
		if e, ok := event.(core.CompactionFailed); ok {
			failed = e
		}
	}
	n := len(kinds)
	if n < 2 || kinds[n-2] != core.EventKindCompactionStarted || kinds[n-1] != core.EventKindCompactionFailed || failed.Cause != models.CodeStoreFailure {
		t.Fatalf("kinds = %v, failed = %+v", kinds, failed)
	}
}

type reportingRecap struct {
	numberedRecap

	usage  models.Usage
	cancel context.CancelFunc
}

// WriteRecap reports usage even if the caller has canceled.
func (r reportingRecap) WriteRecap(ctx context.Context, _ compaction.RecapRequest) (models.Message, error) {
	reply := models.AssistantMessage(goodRecap)
	reply.Usage = r.usage
	if r.cancel != nil {
		r.cancel()
	}
	return reply, ctx.Err()
}

func assertFailedRecapUsage(t *testing.T, events []core.Event, why core.CompactionWhy, cause models.ErrorCode, usage models.Usage) {
	t.Helper()
	if len(events) != 2 || events[0].Kind() != core.EventKindCompactionStarted {
		t.Fatalf("events = %+v, want compaction_started then compaction_failed", events)
	}
	failed, ok := events[1].(core.CompactionFailed)
	if !ok || failed.Why != why || failed.Cause != cause {
		t.Fatalf("failure event = %+v, want why %q and cause %q", events[1], why, cause)
	}
	if failed.RecapUsage == nil || *failed.RecapUsage != usage {
		t.Errorf("failure usage = %+v, want %+v", failed.RecapUsage, usage)
	}
	if failed.RecapElapsedMS <= 0 || failed.RecapElapsedMS > failed.ElapsedMS {
		t.Errorf("the Recap took %v of the %v ms, want a part of them", failed.RecapElapsedMS, failed.ElapsedMS)
	}
}

// TestCompactionFailureKeepsRecapUsage covers failures after the writer reports usage.
func TestCompactionFailureKeepsRecapUsage(t *testing.T) {
	t.Parallel()
	usage := models.Usage{InputTokens: 50, OutputTokens: 10, TotalTokens: 60, CacheReadTokens: 25}
	brokenBuilder := buildFunc(func([]models.Message, compaction.SegmentInfo) (core.Segment, error) {
		return core.Segment{}, errors.New("cannot build segment")
	})
	for _, tc := range []struct {
		name       string
		cancel     bool
		builder    compaction.Builder
		closeFails bool
		cause      models.ErrorCode
	}{
		{name: "writer cancels", cancel: true, cause: models.CodeCanceled},
		{name: "builder fails", builder: brokenBuilder, cause: models.CodeExtensionFailure},
		{name: "store fails", closeFails: true, cause: models.CodeStoreFailure},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := conversation(t)
			before := len(rec.Events())
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			writer := reportingRecap{usage: usage}
			if tc.cancel {
				writer.cancel = cancel
			}
			store := faultyStore{SegmentStore: rec, closeFails: tc.closeFails}
			c := compaction.Compactor{Recap: writer, Builder: tc.builder}
			result, err := compaction.Compact(ctx, store, c, compaction.CompactConfig{KeepMessages: 2})
			if err == nil || result.Replaced || len(rec.Segments()) != 0 || rec.Len() != 4 {
				t.Fatalf("Compact = %+v, %v, with %d segments and %d messages", result, err, len(rec.Segments()), rec.Len())
			}
			assertFailedRecapUsage(t, rec.Events()[before:], core.CompactionWhyOnDemand, tc.cause, usage)
		})
	}
}

// runOnce runs one prompt on record with auto installed and a model that
// answers "still here".
func runOnce(t *testing.T, rec *record.Record, auto *compaction.AutoCompactor) (core.RunResult, *testkit.FakeModel, error) {
	t.Helper()
	model := testkit.NewFakeModel(testkit.Text("still here"))
	agent, err := core.NewSession(context.Background(), core.WithModel(model), core.WithTranscript(rec), core.WithExtension(auto))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = agent.Close(context.Background()) }()
	result, err := agent.Prompt(context.Background(), models.UserMessage("next"))
	return result, model, err
}

// The model reported more tokens than the Messages are estimated to hold, so
// the Session is past the ceiling by the model's count and under it by the
// estimate. The compaction is dropped and the Run goes on with the Context it
// had.
func TestARunGoesOnWhenItsCompactionIsDroppedAndTheEstimateFits(t *testing.T) {
	t.Parallel()
	rec := conversation(t)
	reported := models.AssistantMessage("a3")
	reported.ID = "ma3"
	reported.Usage = models.Usage{InputTokens: 900, OutputTokens: 100}
	if err := rec.Append(reported); err != nil {
		t.Fatal(err)
	}
	auto := compaction.AutoCompact(faultyStore{SegmentStore: rec, closeFails: true}, compaction.Compactor{CeilingTokens: 500})
	result, model, err := runOnce(t, rec, auto)
	if err != nil {
		t.Fatalf("the Run failed with its compaction: %v", err)
	}
	if result.Status != core.RunStatusCompleted || result.FinalMessage == nil || models.TextOf(*result.FinalMessage) != "still here" {
		t.Fatalf("result = %+v", result)
	}
	if _, runs := auto.Last(); runs != 0 || len(rec.Segments()) != 0 {
		t.Fatalf("the dropped compaction counts: runs = %d, segments = %d", runs, len(rec.Segments()))
	}
	request, _ := model.LastRequest()
	if len(request.Messages) != 6 || strings.Contains(models.TextOf(request.Messages[0]), "<segment") {
		t.Fatalf("the Run did not keep the Context it had: %d Messages", len(request.Messages))
	}
	var failed bool
	for _, event := range rec.Events() {
		_, ok := event.(core.CompactionFailed)
		failed = failed || ok
	}
	if !failed {
		t.Error("no compaction_failed Event says the compaction was dropped")
	}
}

// Still past the ceiling after the dropped compaction, the Run ends, and says
// the compaction failed.
func TestARunEndsWhenItsCompactionIsDroppedAndTheContextIsStillPastTheCeiling(t *testing.T) {
	t.Parallel()
	rec := conversation(t)
	auto := compaction.AutoCompact(faultyStore{SegmentStore: rec, closeFails: true}, compaction.Compactor{CeilingTokens: 1})
	result, model, err := runOnce(t, rec, auto)
	if !models.IsCode(err, models.CodeLimitExceeded) || result.Status != core.RunStatusFailed || !strings.Contains(err.Error(), "compaction failed") {
		t.Fatalf("result = %+v, err = %v; want limit_exceeded naming the failed compaction", result, err)
	}
	if model.Calls() != 0 {
		t.Fatalf("the Model was called %d times for a Context past the ceiling", model.Calls())
	}
}

// midRun is a Record with an earlier exchange, then a Run that calls a tool at
// its first Turn and reports more tokens than the ceiling.
func midRun(t *testing.T, auto func(*record.Record) *compaction.AutoCompactor, model *testkit.FakeModel) (core.RunResult, *record.Record, error) {
	t.Helper()
	rec := conversation(t)
	agent, err := core.NewSession(context.Background(), core.WithModel(model), core.WithTranscript(rec),
		core.WithTools(testkit.NewFakeTool("demo.read", "ok")), core.WithExtension(auto(rec)))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = agent.Close(context.Background()) }()
	result, err := agent.Prompt(context.Background(), models.UserMessage("investigate"))
	return result, rec, err
}

func reportingCall() testkit.Script {
	script := testkit.ToolCalls(models.ToolCall{ID: "c1", ToolID: "demo.read", Arguments: []byte(`{}`)})
	script[len(script)-1].Usage = models.Usage{InputTokens: 900, OutputTokens: 100}
	return script
}

// Mid-Run, a compaction whose write fails is dropped and the Run goes on with
// the Context it had, when the estimate of that Context fits the ceiling.
func TestARunGoesOnWhenItsMidRunCompactionIsDropped(t *testing.T) {
	t.Parallel()
	model := testkit.NewFakeModel(reportingCall(), testkit.Text("all done"))
	result, rec, err := midRun(t, func(r *record.Record) *compaction.AutoCompactor {
		return compaction.AutoCompact(faultyStore{SegmentStore: r, closeFails: true}, compaction.Compactor{CeilingTokens: 500})
	}, model)
	if err != nil || result.Status != core.RunStatusCompleted || model.Calls() != 2 {
		t.Fatalf("result = %+v, err = %v, %d calls", result, err, model.Calls())
	}
	if len(rec.Segments()) != 0 {
		t.Fatalf("the dropped compaction left %d Segments", len(rec.Segments()))
	}
	failed := false
	for _, event := range rec.Events() {
		_, ok := event.(core.CompactionFailed)
		failed = failed || ok
	}
	if !failed {
		t.Error("no compaction_failed Event says the compaction was dropped")
	}
}

// threeSegments is a Record with three Segments closed and a Message after them.
func threeSegments(t *testing.T) *record.Record {
	t.Helper()
	rec := conversation(t)
	for i := 1; i <= 3; i++ {
		if i > 1 {
			for _, m := range []models.Message{models.UserMessage("question"), models.AssistantMessage("answer")} {
				m.ID = models.MessageID(fmt.Sprintf("extra-%d-%s", i, m.Role))
				if err := rec.Append(m); err != nil {
					t.Fatal(err)
				}
			}
		}
		if _, err := compaction.Compact(context.Background(), rec, ownSegment(nil), compaction.CompactConfig{}); err != nil {
			t.Fatal(err)
		}
	}
	return rec
}

// A merge whose write fails is dropped like any compaction: the Segments stay
// as they were, an Event says why, and the Segment a compaction closed before
// it stays closed.
func TestAMergeWhoseWriteFailsLeavesTheSegmentsUnmerged(t *testing.T) {
	t.Parallel()
	rec := threeSegments(t)
	before := len(rec.Events())
	result, err := compaction.MergeOldest(context.Background(), faultyStore{SegmentStore: rec, mergeFails: true}, compaction.Compactor{}, 1, compaction.MergeAsk{})
	if err != nil || result.Merged || result.Reason != compaction.MergeReasonWriteFailed || !strings.Contains(result.Error, "disk gone") {
		t.Fatalf("result = %+v, err = %v", result, err)
	}
	if len(rec.Segments()) != 3 || rec.Segments()[0].Number != 1 {
		t.Fatalf("the failed merge changed the Segments: %d", len(rec.Segments()))
	}
	var kinds []core.EventKind
	var failed core.CompactionFailed
	for _, event := range rec.Events()[before:] {
		kinds = append(kinds, event.Kind())
		if e, ok := event.(core.CompactionFailed); ok {
			failed = e
		}
	}
	if len(kinds) != 2 || kinds[0] != core.EventKindCompactionStarted || kinds[1] != core.EventKindCompactionFailed ||
		failed.Cause != models.CodeStoreFailure || failed.Why != core.CompactionWhyPastBudget {
		t.Fatalf("kinds = %v, failed = %+v", kinds, failed)
	}

	more := models.UserMessage("more work")
	more.ID = "more-1"
	if err := rec.Append(more); err != nil {
		t.Fatal(err)
	}
	merging := compaction.Compactor{SegmentBudgetTokens: 1, Cut: compaction.TailBudget{TailTokens: 1}}
	compacted, err := compaction.Compact(context.Background(), faultyStore{SegmentStore: rec, mergeFails: true}, merging, compaction.CompactConfig{})
	if err != nil || !compacted.Replaced || compacted.Merge == nil || compacted.Merge.Reason != compaction.MergeReasonWriteFailed ||
		len(rec.Segments()) != 4 {
		t.Fatalf("compact = %+v, %d Segments; the closed Segment must stay", compacted, len(rec.Segments()))
	}
}

// stopper cancels the Run while its Recap is written.
type stopper struct{ cancel context.CancelFunc }

func (stopper) Name() string { return "stopper" }

func (s stopper) WithAgentModel(models.Model) compaction.RecapWriter { return s }
func (stopper) Validate() error                                      { return nil }
func (s stopper) WriteRecap(ctx context.Context, _ compaction.RecapRequest) (models.Message, error) {
	s.cancel()
	return models.Message{}, ctx.Err()
}

// A Run stopped during its mid-Run compaction ends canceled, and no Segment
// is left.
func TestARunStoppedDuringItsMidRunCompactionEndsCanceled(t *testing.T) {
	t.Parallel()
	rec := conversation(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	model := testkit.NewFakeModel(reportingCall(), testkit.Text("never"))
	agent, err := core.NewSession(context.Background(), core.WithModel(model), core.WithTranscript(rec),
		core.WithTools(testkit.NewFakeTool("demo.read", "ok")),
		core.WithExtension(compaction.AutoCompact(rec, compaction.Compactor{CeilingTokens: 500, Recap: stopper{cancel}})))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = agent.Close(context.Background()) }()
	result, err := agent.Prompt(ctx, models.UserMessage("investigate"))
	if !models.IsCode(err, models.CodeCanceled) || model.Calls() != 1 || len(rec.Segments()) != 0 {
		t.Fatalf("result = %+v, err = %v, %d calls, %d Segments", result, err, model.Calls(), len(rec.Segments()))
	}
}

// The latest Turn starts at the Run's last reply, whatever follows it: tool
// results, a notice, a steer, or the user Message of an interrupt. On the
// Run's first Turn it starts at the Run's first Message, the prompt. With no
// Run to go by, it is the last Message that is not a tool result.
func TestLastTurnStartIsTheRunsLastReply(t *testing.T) {
	t.Parallel()
	user := func(run models.RunID) models.Message {
		m := models.UserMessage("u")
		m.RunID = run
		return m
	}
	reply := func(run models.RunID, calls int) models.Message {
		m := models.AssistantMessage("a")
		m.RunID = run
		for range calls {
			m.ToolCalls = append(m.ToolCalls, models.ToolCall{ID: "c", ToolID: "t"})
		}
		return m
	}
	result := func(run models.RunID) models.Message { return models.Message{RunID: run, Role: models.RoleToolResult} }
	notice := func(run models.RunID) models.Message { return models.Message{RunID: run, Role: models.RoleNotice} }
	cutOff := func(run models.RunID) models.Message {
		m := reply(run, 0)
		m.StopReason = models.StopReasonCutOff
		return m
	}
	for _, c := range []struct {
		name     string
		run      models.RunID
		messages []models.Message
		want     int
	}{
		{"tool results and a notice", "r1", []models.Message{user("r1"), reply("r1", 2), result("r1"), result("r1"), notice("r1")}, 1},
		{"a tool result, a steer and a notice", "r1", []models.Message{user("r1"), reply("r1", 1), result("r1"), user("r1"), notice("r1")}, 1},
		{"an interrupt keeps the cut-off reply", "r1", []models.Message{user("r0"), reply("r0", 0), user("r1"), cutOff("r1"), user("r1")}, 3},
		{"the first Turn keeps the prompt and its notice", "r1", []models.Message{user("r0"), reply("r0", 0), user("r1"), notice("r1")}, 2},
		{"no Run falls back to the last Message that is not a tool result", "", []models.Message{user(""), reply("", 1), result(""), result("")}, 1},
		{"no Run, and a notice last", "", []models.Message{user(""), reply("", 1), result(""), notice("")}, 3},
	} {
		if got := compaction.LastTurnStart(c.messages, c.run); got != c.want {
			t.Errorf("%s: lastTurnStart = %d, want %d", c.name, got, c.want)
		}
	}
}

// Compact writes compaction_started first, then the Segment it closes
// and compaction_ended, or compaction_failed when the Run is stopped during it,
// which leaves the Messages as they were.
func TestCompactWritesItsEventsToTheStoredRecord(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := store.NewMemoryStore()
	writer, err := store.CreateWriter(ctx, st, record.New(record.WithID("cmp-1")), "instance-a")
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"one", "two", "three"} {
		journaltest.Commit(t, writer, models.UserMessage(text))
		journaltest.Commit(t, writer, models.AssistantMessage("ok "+text))
	}
	before := journaltest.StoredKinds(t, st, "cmp-1", 0)
	stopped, stop := context.WithCancel(ctx)
	stop()
	if _, err := compaction.Compact(stopped, writer.Record(), compaction.Compactor{Recap: failingRecap{}}, compaction.CompactConfig{KeepMessages: 2}); err == nil {
		t.Fatal("Compact hid that its Run was stopped")
	}
	if err := writer.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	if writer.Record().Len() != 6 {
		t.Fatalf("a failed compaction changed the Messages: %d", writer.Record().Len())
	}
	got := journaltest.StoredKinds(t, st, "cmp-1", uint64(len(before)))
	if len(got) != 2 || got[0] != core.EventKindCompactionStarted || got[1] != core.EventKindCompactionFailed {
		t.Fatalf("after a failed compaction: %v", got)
	}
	result, err := compaction.Compact(ctx, writer.Record(), compaction.Compactor{}, compaction.CompactConfig{KeepMessages: 2}, compaction.WithCompactionWhy(core.CompactionWhyPastCeiling))
	if err != nil || !result.Replaced {
		t.Fatalf("Compact = %+v, %v", result, err)
	}
	if err := writer.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	got = journaltest.StoredKinds(t, st, "cmp-1", uint64(len(before)+2))
	if len(got) != 3 || got[0] != core.EventKindCompactionStarted || got[1] != core.EventKindSegmentClosed || got[2] != core.EventKindCompactionEnded {
		t.Fatalf("after a compaction: %v", got)
	}
	events, err := store.StoredEvents(ctx, st, "cmp-1", uint64(len(before)+2), 0)
	if err != nil {
		t.Fatal(err)
	}
	if events[0].(core.CompactionStarted).Why != core.CompactionWhyPastCeiling || events[2].(core.CompactionEnded).Why != core.CompactionWhyPastCeiling {
		t.Fatalf("events = %+v", events)
	}
	loaded, err := st.Load(ctx, "cmp-1")
	if err != nil || loaded.Entries[0].Kind != core.EventKindCompactionEnded {
		t.Fatalf("a load starts at %v, %v; want the compaction_ended Checkpoint", loaded.Entries[0].Kind, err)
	}
}
