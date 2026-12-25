package harness

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/postoffice"
	"github.com/jinhuang712/gotato/harness/registry"
	"github.com/jinhuang712/gotato/harness/wording"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

// noticeOf is the notice that a model gets of a letter.
func noticeOf(letter postoffice.Letter) models.Message {
	return models.Message{ID: "n1", Role: models.RoleNotice, Notice: &models.NoticeInfo{Kind: letter.Kind, Source: models.NoticeSourceService}, Parts: letter.Text}
}

// queuedNotice is the Event of a letter that waits.
func queuedNotice(letter postoffice.Letter) core.NoticeQueued {
	return core.NoticeQueued{Header: core.NewHeader(models.SessionID(letter.SessionID), "", 0), Message: noticeOf(letter)}
}

// placeText is the block of a Session that works in folder.
func placeText(folder string) wording.Text {
	return wording.LineBlock("workspace", wording.Tell(wording.Fact{Place: &wording.Place{Folder: folder}}, folder))
}

// lettersOf returns the text of the notices of kind queued after the Event
// numbered after, in order.
func (r *rig) lettersOf(id, kind string, after uint64) []string {
	r.t.Helper()
	var out []string
	for _, event := range r.storedOf(id) {
		if e, ok := event.(core.NoticeQueued); ok && e.Message.Notice.Kind == kind && e.Number > after {
			out = append(out, models.TextOf(e.Message))
		}
	}
	return out
}

// toldOf returns the numbers of the Segments the Session has a letter of, in
// the order they were told.
func (r *rig) toldOf(id string, after uint64) []string {
	r.t.Helper()
	var out []string
	for _, text := range r.lettersOf(id, postoffice.LetterSegmentClosed, after) {
		number, _, _ := strings.Cut(strings.TrimPrefix(text, "Segment "), " ")
		out = append(out, number)
	}
	return out
}

// contextOnDisk is the workspace_context text a rig's Registry reads, which a
// test changes as a person does who edits a rule.
type contextOnDisk struct{ rule atomic.Value }

func (c *contextOnDisk) write(rule string) { c.rule.Store(rule) }

func (c *contextOnDisk) held(models.SessionID) *registry.Snapshot {
	rule, _ := c.rule.Load().(string)
	return &registry.Snapshot{WorkspaceVersion: "w1", Hash: rule, WorkspaceContext: wording.Join("\n\n", placeText("/w"), wording.Plain(rule))}
}

// compactingRig is a rig on model whose tools answer with enough bytes that a
// refused third Turn closes the first, and whose write tool changes app.py.
func compactingRig(t *testing.T, model *scriptedModel, disk *contextOnDisk, edits ...func(*testConfig)) *rig {
	t.Helper()
	big := strings.Repeat("data line ", 12_000)
	return newRig(t, testkit.NewFakeModel(testkit.Text("unused")), func(cfg *testConfig) {
		cfg.NewModel = func(string, string) (models.Model, error) { return model, nil }
		cfg.Registry = holding(disk.held)
		cfg.Tools = []models.Tool{
			stubTool{id: contract.ToolWrite, body: big, meta: map[string]string{contract.MetaPath: "/w/app.py"}},
			stubTool{id: contract.ToolRead, body: big, meta: map[string]string{contract.MetaPath: "/w/app.py"}},
		}
		for _, edit := range edits {
			edit(cfg)
		}
	})
}

func toolStep(id string) testkit.Script {
	return testkit.ToolCalls(models.ToolCall{ID: models.ToolCallID("c" + id), ToolID: id, Arguments: json.RawMessage(`{"path":"app.py"}`)})
}

// segmentTo is a Segment over the Events up to number, in which app.py changed.
func segmentTo(number uint64) core.Segment {
	return core.Segment{Source: core.SegmentSource{FromNumber: 1, ToNumber: number}, Messages: []models.Message{models.UserMessage("closed")}}
}

// closesSegment closes a Segment over the Events up to number.
func closesSegment(rec *record.Record, number uint64) error {
	_, err := rec.CloseSegment(core.CompactionWhyPastCeiling, segmentTo(number), nil, nil)
	return err
}

// mergesSegments merges the oldest count Segments of rec into one.
func mergesSegments(rec *record.Record, count int) error {
	var numbers []int
	var merged core.Segment
	for _, segment := range rec.Segments()[:count] {
		numbers = append(numbers, segment.Number)
		if len(segment.Merged) > 0 {
			merged.Merged = append(merged.Merged, segment.Merged...)
			continue
		}
		merged.Merged = append(merged.Merged, core.MergedSegment{Number: segment.Number, Source: segment.Source})
	}
	merged.Source, merged.Messages = segmentTo(1).Source, segmentTo(1).Messages
	_, err := rec.MergeSegments(core.CompactionWhyPastBudget, merged, numbers, nil, nil)
	return err
}

// What is written between a compaction and the letters that tell of it does
// not hide it: each Segment closed has its letter once, oldest first, a merged
// one has none, and the model gets the workspace context again. With no
// compaction since, a Turn tells nothing, also when a rule changed on disk.
func TestNothingWrittenMeanwhileHidesACompaction(t *testing.T) {
	t.Parallel()
	between := map[string]core.Event{
		"nothing":          nil,
		"a queued message": core.MessageQueued{Message: models.UserMessage("go on"), Source: core.MessageSourceSteer},
		"a queued notice":  queuedNotice(postoffice.Letter{Kind: "other", Text: wording.Plain("hello")}),
		"a metadata write": core.MetadataChanged{Key: contract.SessionTitle, Value: "a title"},
	}
	// Segments 1 and 2 are closed and told of before each compaction.
	for name, compaction := range map[string]struct {
		run  func(rec *record.Record, to uint64, write func()) error
		told []string
	}{
		"closes one": {func(rec *record.Record, to uint64, write func()) error {
			defer write()
			return closesSegment(rec, to)
		}, []string{"3"}},
		"closes two": {func(rec *record.Record, to uint64, write func()) error {
			defer write()
			return errors.Join(closesSegment(rec, to), closesSegment(rec, to))
		}, []string{"3", "4"}},
		"closes one and merges the older": {func(rec *record.Record, to uint64, write func()) error {
			defer write()
			err := closesSegment(rec, to)
			write()
			return errors.Join(err, mergesSegments(rec, 2))
		}, []string{"3"}},
		"closes one and merges it too": {func(rec *record.Record, to uint64, write func()) error {
			defer write()
			err := closesSegment(rec, to)
			write()
			return errors.Join(err, mergesSegments(rec, 3))
		}, []string{"3"}},
		"merges only": {func(rec *record.Record, _ uint64, write func()) error {
			defer write()
			return mergesSegments(rec, 2)
		}, nil},
	} {
		for what, event := range between {
			t.Run(name+" with "+what, func(t *testing.T) {
				t.Parallel()
				ctx := context.Background()
				disk := &contextOnDisk{}
				disk.write("rule alpha")
				r := compactingRig(t, &scriptedModel{steps: []any{toolStep(contract.ToolWrite), testkit.Text("done")}}, disk)
				id := r.create(t.TempDir()).ID
				r.completes(id, contract.Prompt{Text: "write it"}, 1)
				testkit.Eventually(t, "the admission to go", func() bool { return !r.h.isAdmitted(id) })

				writer, err := store.OpenWriter(ctx, r.h.cfg.Store.Records, id, r.h.runner.Instance(), store.WithIdle())
				if err != nil {
					t.Fatal(err)
				}
				rec, to := writer.Record(), writer.Record().Head()
				if err := errors.Join(closesSegment(rec, to), closesSegment(rec, to), writer.Flush(ctx)); err != nil {
					t.Fatal(err)
				}
				before := rec.Head()
				if err := r.h.reserve(id); err != nil {
					t.Fatal(err)
				}
				defer r.h.unreserve(id)
				r.h.tellSegment(id, 2)

				write := func() {
					if event == nil {
						return
					}
					if _, err := writer.Write(ctx, []core.Event{event}); err != nil {
						t.Error(err)
					}
				}
				err = compaction.run(rec, to, write)
				if err != nil {
					t.Fatal(err)
				}
				prepare := func() core.TurnPrepared {
					prepared, err := segmentLetterPreparer{h: r.h}.PrepareTurn(ctx, core.PendingTurn{SessionID: models.SessionID(id), Transcript: writer})
					if err != nil {
						t.Fatal(err)
					}
					return prepared
				}
				if !prepare().Changed {
					t.Error("the compaction was not seen")
				}
				if got := r.toldOf(id, before); !slices.Equal(got, compaction.told) {
					t.Errorf("told of Segments %q, want %q", got, compaction.told)
				}
				if got := r.lettersOf(id, postoffice.LetterWorkspaceContext, before); len(got) != 1 || !strings.Contains(got[0], "rule alpha") {
					t.Errorf("workspace contexts sent = %q, want the one", got)
				}
				disk.write("rule beta")
				stored := len(r.storedOf(id))
				if prepare().Changed || len(r.storedOf(id)) != stored {
					t.Error("a Turn after no compaction told of something")
				}
			})
		}
	}
}

// A person's message that arrives while a compaction merges, after it closed a
// Segment, does not hide that Segment: the first request after the compaction
// tells of it and holds the workspace context, and no later Turn or Run tells
// of it again. A rule that changes on disk in the Run waits for the next one.
func TestASteerDuringAMergeHidesNoClosedSegment(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{contract.MessageSteer, contract.MessageFollowUp} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			var r *rig
			var id string
			disk := &contextOnDisk{}
			disk.write("rule alpha")
			send := func() {
				if status := r.do(http.MethodPost, path(contract.RouteMessages, id), contract.Message{Text: "and be quick", Kind: kind}, nil); status != http.StatusAccepted {
					t.Errorf("the message answered %d", status)
				}
			}
			recap := testkit.Text("## What happened\n- edited app.py")
			model := &scriptedModel{steps: []any{
				toolStep(contract.ToolWrite), testkit.Text("done one"), recap,
				toolStep(contract.ToolWrite), toolStep(contract.ToolRead), overflowPastError(10), recap,
				interleaved{send, recap},
				interleaved{func() { disk.write("rule beta") }, testkit.Text("done two")},
				testkit.Text("quickly done"),
				testkit.Text("done three"),
			}}
			r = compactingRig(t, model, disk)
			id = r.create(t.TempDir()).ID
			r.completes(id, contract.Prompt{Text: "first"}, 1)
			if result, err := r.h.runner.Compact(context.Background(), id, compaction.CompactConfig{KeepMessages: 1}); err != nil || !result.Replaced {
				t.Fatalf("compact = %+v, %v", result, err)
			}
			r.completes(id, contract.Prompt{Text: "second"}, 2)

			var closed, queued, merged uint64
			for _, event := range r.storedOf(id) {
				switch e := event.(type) {
				case core.SegmentClosed:
					if e.Segment.Number == 2 {
						closed = e.Number
					} else if len(e.Segment.Merged) > 0 {
						merged = e.Number
					}
				case core.MessageQueued:
					queued = e.Number
				}
			}
			if closed == 0 || closed >= queued || queued >= merged {
				t.Fatalf("Segment 2 closed at %d, the message queued at %d, the merge at %d: want them in this order", closed, queued, merged)
			}
			requests := model.sent()
			if len(requests) != 10 {
				t.Fatalf("model requests = %d, want 10", len(requests))
			}
			for i, request := range requests[8:] {
				text := textOf(request)
				if strings.Count(text, "Segment 2 closed.") != 1 || strings.Contains(text, "Segment 3 closed.") {
					t.Errorf("request %d after the compaction does not tell of Segment 2 alone, once", i)
				}
				if strings.Count(text, "rule alpha") != 1 || strings.Contains(text, "rule beta") {
					t.Errorf("request %d after the compaction does not hold the Run's workspace context once", i)
				}
			}

			r.completes(id, contract.Prompt{Text: "third"}, 3)
			if got := r.toldOf(id, 0); !slices.Equal(got, []string{"1", "2"}) {
				t.Errorf("told of Segments %q, want 1 and 2 once", got)
			}
			if _, admitted := r.h.toldSegment(id); admitted {
				t.Error("the last Segment told of is kept past the Run's admission")
			}
		})
	}
}

// Going back, and another Daemon, tell of no Segment that was told of or left
// behind, and still see the next compaction.
func TestASegmentIsToldOnceAcrossARewindAndARestart(t *testing.T) {
	t.Parallel()
	recap := testkit.Text("## What happened\n- edited app.py")
	compacts := []any{toolStep(contract.ToolWrite), toolStep(contract.ToolRead), overflowError{}, recap, testkit.Text("done")}
	disk, dir := &contextOnDisk{}, t.TempDir()
	disk.write("rule alpha")
	on := func(cfg *testConfig) { cfg.DataDir = dir }
	first := &scriptedModel{steps: slices.Concat(compacts, []any{testkit.Text("ok")}, compacts, compacts)}
	r := compactingRig(t, first, disk, on)
	id := r.create(t.TempDir()).ID
	r.completes(id, contract.Prompt{Text: "one"}, 1)
	r.completes(id, contract.Prompt{Text: "two"}, 2)
	r.completes(id, contract.Prompt{Text: "three"}, 3)
	told := r.toldOf(id, 0)
	if len(told) < 2 {
		t.Fatalf("told of Segments %q, want one of each compaction", told)
	}
	// The part left behind closed Segments, whose numbers no later one takes.
	r.completes(id, contract.Prompt{Text: "other", Before: r.messageID(id, "three")}, 4)
	again := r.toldOf(id, 0)
	if len(again) <= len(told) || !slices.Equal(again[:len(told)], told) || len(slices.Compact(slices.Sorted(slices.Values(again)))) != len(again) {
		t.Errorf("told of Segments %q, then of %q after going back; want new ones, each once", told, again)
	}

	second := &scriptedModel{steps: slices.Concat([]any{testkit.Text("ok")}, compacts)}
	there := compactingRig(t, second, disk, on)
	there.completes(id, contract.Prompt{Text: "four"}, 5)
	if got := there.toldOf(id, 0); !slices.Equal(got, again) {
		t.Errorf("another Daemon told of Segments %q, want no more than %q", got, again)
	}
	there.completes(id, contract.Prompt{Text: "five"}, 6)
	if got := there.toldOf(id, 0); len(got) <= len(again) || slices.Contains(again, got[len(got)-1]) {
		t.Errorf("after another compaction the letters are of %q, want one more than %q", got, again)
	}
}

// The watch reads a Session's Events beside the Run, so it may see that a
// Segment closed only once the Run is over. The next Run does not tell of it
// again.
func TestASegmentTheWatchReadsLateIsToldOnce(t *testing.T) {
	t.Parallel()
	disk := &contextOnDisk{}
	disk.write("rule alpha")
	r := compactingRig(t, &scriptedModel{steps: []any{
		toolStep(contract.ToolWrite), toolStep(contract.ToolRead), overflowError{},
		testkit.Text("## What happened\n- edited app.py"), testkit.Text("done"), testkit.Text("ok"),
	}}, disk)
	id := r.create(t.TempDir()).ID
	r.completes(id, contract.Prompt{Text: "one"}, 1)
	for _, event := range r.storedOf(id) {
		if e, ok := event.(core.SegmentClosed); ok {
			r.h.noteClosed(id, e.Segment)
		}
	}
	r.completes(id, contract.Prompt{Text: "two"}, 2)
	if got := r.toldOf(id, 0); !slices.Equal(got, []string{"1"}) {
		t.Errorf("told of Segments %q, want 1 once", got)
	}
}
