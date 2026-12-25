package compaction_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
	"github.com/jinhuang712/gotato/runtime/record"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
)

// The tests of the frame (decision 046): fake parts that break each rule, run
// over a store that is not a record.Record, so they also show that any
// Transcript that implements SegmentStore compacts.

// fakeStore is a SegmentStore over plain slices. It counts the batches it is
// asked to write and keeps what it was given.
type fakeStore struct {
	segments    []core.Segment
	tail        []models.Message
	positions   map[models.MessageID]core.MessagePosition
	events      []core.Event
	compactions []core.Compaction
	maxSegment  int
	closes      int
	merges      int
	// panicOnWrite makes the batches panic, as a faulty store may.
	panicOnWrite bool
}

var base = time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC)

func newFakeStore(messages ...models.Message) *fakeStore {
	f := &fakeStore{positions: map[models.MessageID]core.MessagePosition{}}
	for i, m := range messages {
		f.tail = append(f.tail, m)
		f.positions[m.ID] = core.MessagePosition{ID: m.ID, Number: uint64(i + 1), Time: base.Add(time.Duration(i) * time.Minute)}
	}
	return f
}

func (f *fakeStore) ID() string                               { return "fake" }
func (f *fakeStore) Tail() []models.Message                   { return compaction.CloneAll(f.tail) }
func (f *fakeStore) NextSegment() int                         { return f.maxSegment + 1 }
func (f *fakeStore) Emit(_ context.Context, event core.Event) { f.events = append(f.events, event) }
func (f *fakeStore) Segments() []core.Segment                 { return compaction.CloneSegments(f.segments) }
func (f *fakeStore) Position(id models.MessageID) (core.MessagePosition, bool) {
	p, ok := f.positions[id]
	return p, ok
}

func (f *fakeStore) CloseSegment(_ core.CompactionWhy, segment core.Segment, tail []models.Message, done *core.Compaction) (core.Segment, error) {
	if f.panicOnWrite {
		panic("store exploded")
	}
	f.closes++
	f.maxSegment = max(f.maxSegment, segment.Number)
	f.segments = append(f.segments, segment.Clone())
	f.tail = compaction.CloneAll(tail)
	if done != nil {
		f.compactions = append(f.compactions, *done)
	}
	return segment, nil
}

func (f *fakeStore) MergeSegments(_ core.CompactionWhy, merged core.Segment, replaces []int, tail []models.Message, done *core.Compaction) (core.Segment, error) {
	if f.panicOnWrite {
		panic("store exploded")
	}
	f.merges++
	f.maxSegment = max(f.maxSegment, merged.Number)
	f.segments = append([]core.Segment{merged.Clone()}, f.segments[len(replaces):]...)
	f.tail = compaction.CloneAll(tail)
	if done != nil {
		f.compactions = append(f.compactions, *done)
	}
	return merged, nil
}

func (f *fakeStore) kinds() []core.EventKind {
	var out []core.EventKind
	for _, event := range f.events {
		out = append(out, event.Kind())
	}
	return out
}

func (f *fakeStore) failure() core.CompactionFailed {
	for _, event := range f.events {
		if failed, ok := event.(core.CompactionFailed); ok {
			return failed
		}
	}
	return core.CompactionFailed{}
}

// The conversation of the tests: two Runs. Run r1 asks, calls a tool and
// answers; run r2 asks and answers.
func frameMessages() []models.Message {
	text := func(role models.Role, id, run, s string) models.Message {
		m := models.Message{ID: models.MessageID(id), RunID: models.RunID(run), Role: role, Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: s}}}
		if role == models.RoleAssistant {
			m.StopReason = models.StopReasonEndTurn
		}
		return m
	}
	call := text(models.RoleAssistant, "m2", "r1", "")
	call.Parts = nil
	call.StopReason = models.StopReasonToolCalls
	call.ToolCalls = []models.ToolCall{{ID: "c1", ToolID: "payments.get_batch", Arguments: []byte(`{"batch_id":"B-1"}`)}}
	result := text(models.RoleToolResult, "m3", "r1", "batch B-1: 3 failed")
	result.ToolResult = &models.ToolResult{CallID: "c1", Status: models.ToolResultStatusOK}
	return []models.Message{
		text(models.RoleUser, "m1", "r1", "why did charges fail?"),
		call,
		result,
		text(models.RoleAssistant, "m4", "r1", "three failed on a timeout"),
		text(models.RoleUser, "m5", "r2", "retry them"),
		text(models.RoleAssistant, "m6", "r2", "retried"),
	}
}

// partFunc makes a part out of a func, for the fake parts below.
type cutFunc func([]models.Message, compaction.CutInfo) int

func (f cutFunc) Cut(stretch []models.Message, info compaction.CutInfo) int { return f(stretch, info) }

type buildFunc func([]models.Message, compaction.SegmentInfo) (core.Segment, error)

func (f buildFunc) Build(closed []models.Message, info compaction.SegmentInfo) (core.Segment, error) {
	return f(closed, info)
}

type pickFunc func([]core.Segment, int) int

func (f pickFunc) Pick(segments []core.Segment, budget int) int { return f(segments, budget) }

type triggerFunc func(compaction.TurnState) (core.CompactionWhy, bool)

func (f triggerFunc) Due(_ context.Context, state compaction.TurnState) (core.CompactionWhy, bool) {
	return f(state)
}

// compactFake runs a Compact of store with the Compactor and keeps its
// default Cutter: the last two Messages stay.
func compactFake(store *fakeStore, c compaction.Compactor) (compaction.Result, error) {
	cfg := compaction.CompactConfig{}
	if c.Cut == nil {
		cfg.KeepMessages = 2
	}
	return compaction.Compact(context.Background(), store, c, cfg)
}

// A Compactor works over any SegmentStore: one batch, a Segment stamped by the
// frame, the tail kept as committed, the Events in order.
func TestAnyStoreCompactsInOneBatchAndTheFrameStampsTheSegment(t *testing.T) {
	t.Parallel()
	store := newFakeStore(frameMessages()...)
	// The Builder returns what it likes in the fields the frame owns.
	builder := buildFunc(func(closed []models.Message, info compaction.SegmentInfo) (core.Segment, error) {
		built, err := compaction.CodeSegments{}.Build(closed, info)
		built.Number, built.From, built.Merged = 99, base.Add(-time.Hour), []core.MergedSegment{{Number: 7}}
		built.Source = core.SegmentSource{FromNumber: 1000, ToNumber: 2000}
		for i := range built.Messages {
			built.Messages[i].ID = "builder-chose-this"
		}
		return built, err
	})
	result, err := compactFake(store, compaction.Compactor{Builder: builder, Recap: compaction.TruncateRecap{}})
	if err != nil || !result.Replaced {
		t.Fatalf("result = %+v, %v", result, err)
	}
	if store.closes != 1 || store.merges != 0 {
		t.Fatalf("%d close batches and %d merge batches, want one", store.closes, store.merges)
	}
	segment := store.segments[0]
	if segment.Number != 1 || len(segment.Merged) != 0 || segment.Source.FromNumber != 1 || segment.Source.ToNumber != 4 || !segment.From.Equal(base) || !segment.To.Equal(base.Add(3*time.Minute)) {
		t.Fatalf("the frame did not stamp the Segment: %+v", segment)
	}
	for i, m := range segment.Messages {
		if want := models.MessageID(fmt.Sprintf("segment-1-%d", i+1)); m.ID != want {
			t.Errorf("Message %d has ID %q, want %q", i+1, m.ID, want)
		}
	}
	// The Recap is appended, escaped, by the frame.
	last := segment.Messages[len(segment.Messages)-1]
	if recap := last.Parts[len(last.Parts)-1]; recap.Metadata[core.MetaTag] != core.TagRecap || !strings.HasPrefix(recap.Text, "<recap n=\"1\">\n") || segment.Recap == "" {
		t.Fatalf("the Recap part = %+v", recap)
	}
	// The tail is the two last Messages as committed.
	if want := frameMessages()[4:]; len(store.tail) != 2 || store.tail[0].ID != want[0].ID || store.tail[1].ID != want[1].ID {
		t.Fatalf("tail = %+v", store.tail)
	}
	want := []core.EventKind{core.EventKindCompactionStarted}
	if got := store.kinds(); !slices.Equal(got, want) {
		t.Errorf("Events = %v, want %v", got, want)
	}
}

// A part's argument is a copy: a Cutter, a Builder and a Recap writer that
// scribble over what they are given change nothing the frame keeps.
func TestAPartGetsACopyOfTheMessages(t *testing.T) {
	t.Parallel()
	store := newFakeStore(frameMessages()...)
	scribble := func(messages []models.Message) {
		for i := range messages {
			messages[i].ID = "scribbled"
			for j := range messages[i].Parts {
				messages[i].Parts[j].Text = "scribbled"
			}
			if messages[i].ToolResult != nil {
				messages[i].ToolResult.CallID = "scribbled"
			}
		}
	}
	c := compaction.Compactor{
		Cut: cutFunc(func(stretch []models.Message, _ compaction.CutInfo) int { scribble(stretch); return 4 }),
		Builder: buildFunc(func(closed []models.Message, info compaction.SegmentInfo) (core.Segment, error) {
			scribble(closed)
			return compaction.CodeSegments{}.Build(frameMessages()[:4], info)
		}),
	}
	if _, err := compaction.Compact(context.Background(), store, c, compaction.CompactConfig{}); err != nil {
		t.Fatal(err)
	}
	if want := frameMessages()[4:]; store.tail[0].ID != want[0].ID || models.TextOf(store.tail[1]) != models.TextOf(want[1]) {
		t.Fatalf("the tail was changed by a part: %+v", store.tail)
	}
	var segmentText strings.Builder
	for _, m := range store.segments[0].Messages {
		segmentText.WriteString(models.TextOf(m))
	}
	if !strings.Contains(segmentText.String(), "why did charges fail?") {
		t.Fatalf("the Segment was built from scribbled Messages: %q", segmentText.String())
	}
}

// A bad cut drops the compaction: an index outside the stretch fails it, with
// the Events of a dropped compaction and nothing written.
func TestACutOutsideTheStretchDropsTheCompaction(t *testing.T) {
	t.Parallel()
	for name, cut := range map[string]int{"negative": -1, "past the end": 7} {
		t.Run(name, func(t *testing.T) {
			store := newFakeStore(frameMessages()...)
			_, err := compaction.Compact(context.Background(), store, compaction.Compactor{Cut: cutFunc(func([]models.Message, compaction.CutInfo) int { return cut })}, compaction.CompactConfig{})
			if !errors.Is(err, compaction.ErrBadPart) || !models.IsCode(err, models.CodeExtensionFailure) {
				t.Fatalf("err = %v, want ErrBadPart", err)
			}
			if store.closes != 0 || len(store.segments) != 0 || len(store.tail) != 6 {
				t.Fatalf("a bad cut changed the store: %d batches, %d Segments, %d tail", store.closes, len(store.segments), len(store.tail))
			}
			want := []core.EventKind{core.EventKindCompactionStarted, core.EventKindCompactionFailed}
			if got := store.kinds(); !slices.Equal(got, want) || store.failure().Cause != models.CodeExtensionFailure {
				t.Fatalf("Events = %v, failure = %+v", got, store.failure())
			}
		})
	}
}

// A cut that falls between a tool call and its results moves forward to the
// next Turn boundary, so the call keeps its results; a cut of 0 closes nothing.
func TestACutInsideAToolCallMovesToATurnBoundary(t *testing.T) {
	t.Parallel()
	store := newFakeStore(frameMessages()...)
	// Index 2 is the tool result of the call at index 1.
	result, err := compaction.Compact(context.Background(), store, compaction.Compactor{Cut: cutFunc(func([]models.Message, compaction.CutInfo) int { return 2 })}, compaction.CompactConfig{})
	if err != nil || !result.Replaced || result.Compaction.ReplacedMessages != 3 {
		t.Fatalf("result = %+v, %v", result, err)
	}
	if store.tail[0].ID != "m4" || len(store.tail) != 3 {
		t.Fatalf("the tail starts at %q with %d Messages, want m4 and 3", store.tail[0].ID, len(store.tail))
	}
	none := newFakeStore(frameMessages()...)
	cutNothing := compaction.Compactor{Cut: cutFunc(func([]models.Message, compaction.CutInfo) int { return 0 })}
	result, err = compaction.Compact(context.Background(), none, cutNothing, compaction.CompactConfig{})
	if err != nil || result.Replaced || result.Reason != compaction.CompactReasonNothingToClose || len(none.events) != 0 {
		t.Fatalf("a cut of 0: %+v, %v, %d Events", result, err, len(none.events))
	}
}

// Mid-Run the frame keeps the Run's last Turn whatever the Cutter says: a
// Cutter that closes everything still leaves the tool call and its result, so
// the model call that follows continues from them.
func TestTheFrameKeepsARunsLastTurnWhateverTheCutterSays(t *testing.T) {
	t.Parallel()
	closeAll := cutFunc(func(stretch []models.Message, _ compaction.CutInfo) int { return len(stretch) })
	model := testkit.NewFakeModel(reportingCall(), testkit.Text("all done"))
	result, rec, err := midRun(t, func(r *record.Record) *compaction.AutoCompactor {
		return compaction.AutoCompact(r, compaction.Compactor{CeilingTokens: 500, Cut: closeAll})
	}, model)
	if err != nil || result.Status != core.RunStatusCompleted || model.Calls() != 2 {
		t.Fatalf("result = %+v, err = %v, %d calls", result, err, model.Calls())
	}
	if len(rec.Segments()) != 1 {
		t.Fatalf("%d Segments, want the one the compaction closed", len(rec.Segments()))
	}
	request, _ := model.LastRequest()
	var calledTool, gotResult bool
	for _, m := range request.Messages {
		calledTool = calledTool || len(m.ToolCalls) > 0
		gotResult = gotResult || m.ToolResult != nil
	}
	if !calledTool || !gotResult {
		t.Fatalf("the second request lost the Run's last Turn: %d Messages, call %v, result %v", len(request.Messages), calledTool, gotResult)
	}
}

// The defaults, each one a part like any other.
func TestTheDefaultParts(t *testing.T) {
	t.Parallel()
	trigger := compaction.CeilingTrigger{}
	for name, tc := range map[string]struct {
		state compaction.TurnState
		why   core.CompactionWhy
		due   bool
	}{
		"an overflow":                        {compaction.TurnState{Overflow: true, Turn: 2}, core.CompactionWhyOverflow, true},
		"past the ceiling":                   {compaction.TurnState{Tokens: 101, CeilingTokens: 100, Turn: 4}, core.CompactionWhyPastCeiling, true},
		"at the ceiling":                     {compaction.TurnState{Tokens: 100, CeilingTokens: 100, Turn: 4}, "", false},
		"no ceiling":                         {compaction.TurnState{Tokens: 1 << 30, Turn: 4}, "", false},
		"Segments past budget, first Turn":   {compaction.TurnState{Turn: 1, SegmentTokens: 11, BudgetTokens: 10}, core.CompactionWhyPastBudget, true},
		"Segments past budget, a later Turn": {compaction.TurnState{Turn: 2, SegmentTokens: 11, BudgetTokens: 10}, "", false},
		"the ceiling comes before budget":    {compaction.TurnState{Turn: 1, Tokens: 200, CeilingTokens: 100, SegmentTokens: 11, BudgetTokens: 10}, core.CompactionWhyPastCeiling, true},
	} {
		if why, due := trigger.Due(context.Background(), tc.state); why != tc.why || due != tc.due {
			t.Errorf("%s: Due = %q, %v; want %q, %v", name, why, due, tc.why, tc.due)
		}
	}

	messages := frameMessages()
	if got := (compaction.TailBudget{KeepMessages: 2}).Cut(messages, compaction.CutInfo{}); got != 4 {
		t.Errorf("KeepMessages 2: cut %d, want 4", got)
	}
	if got := (compaction.TailBudget{KeepMessages: 4}).Cut(messages, compaction.CutInfo{}); got != 3 {
		t.Errorf("KeepMessages 4 falls on the tool result and moves to the next Turn: cut %d, want 3", got)
	}
	if got := (compaction.TailBudget{KeepMessages: 50}).Cut(messages, compaction.CutInfo{}); got != 0 {
		t.Errorf("KeepMessages 50: cut %d, want 0", got)
	}

	segments := []core.Segment{
		{Number: 1, Messages: []models.Message{models.UserMessage(strings.Repeat("x", 400))}},
		{Number: 2, Messages: []models.Message{models.UserMessage(strings.Repeat("x", 400))}},
		{Number: 3, Messages: []models.Message{models.UserMessage(strings.Repeat("x", 400))}},
	}
	each := compaction.EstimateTokens(segments[0].Messages)
	picker := compaction.OldestToHalf{}
	for name, tc := range map[string]struct{ budget, want int }{
		"under budget":                    {each * 3, 0},
		"over, the last fits in half":     {each*3 - 1, 2},
		"over, none left fits in half":    {each - 1, 3},
		"over by a little keeps at least": {each*2 + each/2, 2},
	} {
		if got := picker.Pick(segments, tc.budget); got != tc.want {
			t.Errorf("%s: Pick = %d, want %d", name, got, tc.want)
		}
	}
	if got := picker.Pick(segments[:1], 1); got != 0 {
		t.Errorf("one Segment: Pick = %d, want 0", got)
	}
}

// Compact refuses a nil store, also one that holds a nil pointer.
func TestCompactRefusesANilStore(t *testing.T) {
	t.Parallel()
	var nilRecord *record.Record
	for name, store := range map[string]compaction.SegmentStore{"nil": nil, "a nil Record": nilRecord} {
		if _, err := compaction.Compact(context.Background(), store, compaction.Compactor{}, compaction.CompactConfig{}); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}
