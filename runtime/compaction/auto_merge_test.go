package compaction_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/runtime/store"
)

// limitedRefusalError is a refusal that names the limit of the request.
type limitedRefusalError struct{ limit int }

func (limitedRefusalError) Error() string { return "refused: the prompt is too long" }

func (limitedRefusalError) ContextOverflow() bool { return true }

func (r limitedRefusalError) ContextLimit() int { return r.limit }

func TestTurnOneMergesSegmentsAtTheReloadedTokenRate(t *testing.T) {
	t.Parallel()
	f := segmentsFixture(t, 1, nil)
	compactCountedStretch(t, f)
	f.user("next-run", "next", 503)
	if err := f.writer.Release(f.ctx); err != nil {
		t.Fatal(err)
	}
	writer, err := store.OpenWriter(f.ctx, f.store, f.rec.ID(), "instance-b")
	if err != nil {
		t.Fatal(err)
	}
	reloaded := writer.Record()
	_, total := sizes(reloaded.Segments())
	var state compaction.TurnState
	auto := compaction.AutoCompact(reloaded, compaction.Compactor{
		SegmentBudgetTokens: total,
		Trigger: triggerFunc(func(next compaction.TurnState) (core.CompactionWhy, bool) {
			state = next
			return (compaction.CeilingTrigger{}).Due(f.ctx, next)
		}),
	})
	prepared, err := auto.PrepareTurn(f.ctx, core.PendingTurn{RunID: "next-run", Turn: 1})
	if state.SegmentTokens != total || state.BudgetTokens != total/countedTokenRate {
		t.Fatalf("Turn 1 state = %+v, want %d Segment tokens and a %d-token budget", state, total, total/countedTokenRate)
	}
	// What an inspection shows is the budget the check used, after the merge too.
	if got := auto.SegmentBudgetTokens(); got != state.BudgetTokens {
		t.Fatalf("SegmentBudgetTokens = %d, want the %d of the check", got, state.BudgetTokens)
	}
	if !prepared.Changed || err != nil {
		t.Fatalf("PrepareTurn = %+v, %v, want the Segments merged", prepared, err)
	}
	if err := writer.Flush(f.ctx); err != nil {
		t.Fatal(err)
	}
	viewed, err := store.View(f.ctx, f.store, f.rec.ID())
	if err != nil {
		t.Fatal(err)
	}
	if segments := viewed.Segments(); len(segments) != 1 || !slices.Equal(segments[0].Numbers(), []int{1, 2}) {
		t.Fatalf("Segments after Turn 1 = %+v, want one merged Segment", segments)
	}
	if reasons := whyOf(viewed); len(reasons) != 3 || reasons[2] != core.CompactionWhyPastBudget {
		t.Fatalf("compaction reasons = %v, want two closings and past_budget", reasons)
	}
}

// segmented is a stored Session with n Segments of about 450 tokens each,
// closed on demand and never merged, whose later Runs compact by policy.
func segmented(t *testing.T, n int, policy func(segments int) compaction.Compactor) *live {
	t.Helper()
	l := newLive(t, compaction.Compactor{})
	for i := 1; i <= n; i++ {
		l.must(testkit.NewFakeModel(answering(strings.Repeat("y", 800))), fmt.Sprintf("question %d: %s", i, strings.Repeat("x", 800)))
		result, err := compaction.Compact(context.Background(), l.writer.Record(), ownSegment(nil), compaction.CompactConfig{})
		if err != nil || !result.Replaced {
			t.Fatalf("Segment %d: %+v, %v", i, result, err)
		}
	}
	l.auto = compaction.AutoCompact(l.writer.Record(), policy(l.segmentTokens()))
	return l
}

// Segments past their budget at the start of a Run are merged before its first
// call, with no Segment to close, and the first request opens with the merged
// Segment. A Run under the budget merges nothing.
func TestSegmentsPastTheirBudgetAreMergedBeforeARunsFirstCall(t *testing.T) {
	t.Parallel()
	l := segmented(t, 4, func(tokens int) compaction.Compactor {
		return compaction.Compactor{SegmentBudgetTokens: tokens - 100}
	})
	model := &stepModel{steps: []any{answering("hello again"), answering("and again")}}
	result, err := l.run(model, "a new question", "ok")
	if err != nil || result.Status != core.RunStatusCompleted {
		t.Fatalf("result = %+v, err = %v", result, err)
	}
	if got := whyOf(l.writer.Record()); len(got) != 5 || got[4] != core.CompactionWhyPastBudget {
		t.Fatalf("compactions = %v, want four closings and one past_budget", got)
	}
	if !l.merged() || l.segmentCount() >= 4 {
		t.Fatalf("%d Segments, merged first: %v", l.segmentCount(), l.merged())
	}
	first := model.requests[0].Messages
	if !strings.HasPrefix(models.TextOf(first[0]), `<segment n="1-`) || models.TextOf(first[len(first)-1]) != "a new question" {
		t.Fatalf("the first request opens with %q and ends with %q", models.TextOf(first[0]), models.TextOf(first[len(first)-1]))
	}
	// Now under the budget: the next Run merges nothing.
	if _, err := l.run(model, "one more", "ok"); err != nil {
		t.Fatal(err)
	}
	if got := whyOf(l.writer.Record()); len(got) != 5 {
		t.Fatalf("compactions = %v, want no more", got)
	}
}

// A merge that fails at the start of a Run is not a step the Run needs: the Run
// goes on with the Segments as they were, and the next Run tries again.
func TestAFailedMergeAtTheStartOfARunLetsTheRunGoOn(t *testing.T) {
	t.Parallel()
	broken := compaction.ModelRecap{Model: errModel{errors.New("gateway down")}}
	l := segmented(t, 4, func(tokens int) compaction.Compactor {
		return compaction.Compactor{SegmentBudgetTokens: tokens - 100, Recap: broken}
	})
	result, err := l.run(testkit.NewFakeModel(answering("fine")), "go on", "ok")
	if err != nil || result.Status != core.RunStatusCompleted {
		t.Fatalf("result = %+v, err = %v", result, err)
	}
	if l.merged() || l.segmentCount() != 4 {
		t.Fatalf("%d Segments, merged: %v; a failed merge must leave them", l.segmentCount(), l.merged())
	}
	failed := func() (n int) {
		for _, event := range l.writer.Record().Events() {
			if _, ok := event.(core.CompactionFailed); ok {
				n++
			}
		}
		return n
	}
	if failed() != 1 {
		t.Errorf("%d compaction_failed Events, want 1", failed())
	}
	if _, err := l.run(testkit.NewFakeModel(answering("still fine")), "and again", "ok"); err != nil || failed() != 2 {
		t.Errorf("the next Run did not try the merge again: err %v, %d failures", err, failed())
	}
}

// A Run past the ceiling closes a Segment and, the Segments being past their
// budget, merges the oldest, in the same Turn, and goes on.
func TestARunPastTheCeilingMergesTheOldestSegmentsToo(t *testing.T) {
	t.Parallel()
	l := segmented(t, 3, func(tokens int) compaction.Compactor {
		// Synthetic 400 -> 9000 usage jump implies the 4x max token rate (~5220 tokens post-compaction).
		return compaction.Compactor{CeilingTokens: 6000, SegmentBudgetTokens: tokens + 30}
	})
	model := &stepModel{steps: []any{calling("1", 400, 10), calling("2", 9000, 1000), answering("all done")}}
	result, err := l.run(model, "investigate", strings.Repeat("log line ", 350))
	if err != nil || result.Status != core.RunStatusCompleted || models.TextOf(*result.FinalMessage) != "all done" {
		t.Fatalf("result = %+v, err = %v", result, err)
	}
	got := whyOf(l.writer.Record())
	if len(got) != 5 || got[3] != core.CompactionWhyPastCeiling || got[4] != core.CompactionWhyPastCeiling {
		t.Fatalf("compactions = %v, want three on_demand closings, then a closing and a merge, both past_ceiling", got)
	}
	third := model.requests[2].Messages
	if !strings.HasPrefix(models.TextOf(third[0]), `<segment n="1-`) {
		t.Fatalf("the third request opens with %q, want the merged Segment", models.TextOf(third[0]))
	}
	n := len(third)
	if third[n-1].Role != models.RoleToolResult || third[n-1].ToolResult.CallID != "c2" {
		t.Fatal("the request does not end with the latest tool result")
	}
}

// overflowFixture is a Session with three Segments under their budget and two
// finished Runs that are not closed yet: the compaction an overflow brings
// closes the first of them, which takes the Segments past their budget.
func overflowFixture(t *testing.T, recap compaction.RecapWriter) *live {
	t.Helper()
	l := segmented(t, 3, func(tokens int) compaction.Compactor {
		return compaction.Compactor{SegmentBudgetTokens: tokens + 60, Recap: recap}
	})
	l.must(testkit.NewFakeModel(answering("reply")), "question 4: "+strings.Repeat("x", 800))
	l.must(testkit.NewFakeModel(answering("reply")), "question 5: "+strings.Repeat("x", 800))
	return l
}

// The provider refuses a request as too long: the Session is compacted, the
// Segments past their budget merge in that same Turn, and the call is sent
// again, once, from a request that opens with the merged Segment.
func TestARefusalMergesTheOldestSegmentsAndSendsTheCallAgain(t *testing.T) {
	t.Parallel()
	l := overflowFixture(t, nil)
	model := &stepModel{steps: []any{refusal{}, answering("fits now")}}
	result, err := l.run(model, "six", "ok")
	if err != nil || result.Status != core.RunStatusCompleted || model.calls() != 2 {
		t.Fatalf("result = %+v, err = %v, %d calls", result, err, model.calls())
	}
	got := whyOf(l.writer.Record())
	if len(got) != 5 || got[3] != core.CompactionWhyOverflow || got[4] != core.CompactionWhyOverflow {
		t.Fatalf("compactions = %v, want three closings, then an overflow closing and an overflow merge", got)
	}
	refused, sent := model.requests[0].Messages, model.requests[1].Messages
	if compaction.EstimateTokens(sent) >= compaction.EstimateTokens(refused) || !strings.HasPrefix(models.TextOf(sent[0]), `<segment n="1-`) {
		t.Fatalf("the second request has %d tokens against %d, and opens with %q", compaction.EstimateTokens(sent), compaction.EstimateTokens(refused), models.TextOf(sent[0]))
	}
	if last := models.TextOf(sent[len(sent)-1]); last != "six" {
		t.Errorf("the request ends with %q, want the prompt of the Run", last)
	}
}

// The limit a refusal names sizes the merge: Segments well under the default
// budget are merged when they are past the limit the provider named, and a
// refusal that names none, or a bigger limit, leaves them, so the refusal
// stands.
func TestTheLimitARefusalNamesSizesTheMerge(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name       string
		refusal    error
		wantMerged bool
	}{
		{"names a limit", limitedRefusalError{limit: 600}, true},
		{"names none", refusal{}, false},
		{"names a limit above the budget", limitedRefusalError{limit: 100000}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := segmented(t, 3, func(int) compaction.Compactor { return compaction.Compactor{} })
			model := &stepModel{steps: []any{tc.refusal, answering("fits now")}}
			result, err := l.run(model, "four", "ok")
			if tc.wantMerged {
				if err != nil || result.Status != core.RunStatusCompleted || model.calls() != 2 {
					t.Fatalf("result = %+v, err = %v, %d calls", result, err, model.calls())
				}
			} else if !models.IsCode(err, models.CodeContextOverflow) || model.calls() != 1 {
				t.Fatalf("err = %v, %d calls; the refusal should stand", err, model.calls())
			}
			if l.merged() != tc.wantMerged {
				t.Fatalf("merged = %v, want %v (%d Segments)", l.merged(), tc.wantMerged, l.segmentCount())
			}
		})
	}
}

// When the Recap of the merge on an overflow fails, nothing is merged, but the
// Segment that was closed made the request shorter: it is sent again, and the
// provider says whether it fits. A second refusal ends the Run with its code.
func TestAFailedMergeOnAnOverflowStillSendsTheShorterRequest(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		second any
		code   models.ErrorCode
	}{
		"it fits":                 {answering("fits now"), ""},
		"it is refused as before": {refusal{}, models.CodeContextOverflow},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			l := overflowFixture(t, compaction.ModelRecap{Model: errModel{errors.New("gateway down")}})
			model := &stepModel{steps: []any{refusal{}, tc.second, answering("never")}}
			_, err := l.run(model, "six", "ok")
			if (err != nil) != (tc.code != "") || (err != nil && !models.IsCode(err, tc.code)) || model.calls() != 2 {
				t.Fatalf("err = %v after %d calls, want the code %q after 2", err, model.calls(), tc.code)
			}
			if l.merged() || l.segmentCount() != 4 {
				t.Errorf("merged = %v with %d Segments, want the three and the one the compaction closed", l.merged(), l.segmentCount())
			}
		})
	}
}

// When nothing can be closed and the merge fails, the request would be sent as
// it was refused: the Run ends with context_overflow, and the error says why.
func TestAFailedMergeWithNothingToCloseEndsTheRunWithContextOverflow(t *testing.T) {
	t.Parallel()
	l := segmented(t, 3, func(int) compaction.Compactor {
		return compaction.Compactor{Recap: compaction.ModelRecap{Model: errModel{errors.New("gateway down")}}}
	})
	model := &stepModel{steps: []any{limitedRefusalError{limit: 600}, answering("never")}}
	_, err := l.run(model, "four", "ok")
	if !models.IsCode(err, models.CodeContextOverflow) || model.calls() != 1 {
		t.Fatalf("err = %v, %d calls", err, model.calls())
	}
	if !strings.Contains(err.Error(), "nothing was merged") || !strings.Contains(err.Error(), "the Recap failed") || strings.Contains(err.Error(), "gateway down") {
		t.Errorf("the error does not say why: %v", err)
	}
}

// With nothing to close, an overflow still merges the Segments that are past
// the limit.
func TestAnOverflowWithNothingToCloseStillMergesTheSegments(t *testing.T) {
	t.Parallel()
	l := segmented(t, 3, func(int) compaction.Compactor { return compaction.Compactor{} })
	model := &stepModel{steps: []any{limitedRefusalError{limit: 600}, answering("fits now")}}
	result, err := l.run(model, "four", "ok")
	if err != nil || result.Status != core.RunStatusCompleted || !l.merged() {
		t.Fatalf("result = %+v, err = %v, merged %v", result, err, l.merged())
	}
	if got := whyOf(l.writer.Record()); len(got) != 4 || got[3] != core.CompactionWhyOverflow {
		t.Fatalf("compactions = %v, want three closings and one overflow merge", got)
	}
}

// A merge alone is a compaction of the Run, as the Record's log has it.
func TestAMergeAloneCountsAsACompaction(t *testing.T) {
	t.Parallel()
	f := segmentsFixture(t, 3, nil)
	_, total := sizes(f.rec.Segments())
	auto := compaction.AutoCompact(f.rec, compaction.Compactor{SegmentBudgetTokens: total - 100})
	prepared, err := auto.PrepareTurn(f.ctx, core.PendingTurn{RunID: "next", Turn: 1})
	if err != nil || !prepared.Changed {
		t.Fatalf("prepare = %+v, %v, want the oldest Segments merged", prepared, err)
	}
	if _, runs := auto.Last(); runs != 1 {
		t.Errorf("Last counts %d compactions after one merge", runs)
	}
}

// A Turn compacts at most once: a Turn that merged at its start is not
// compacted again by an overflow after it.
func TestATurnThatMergedIsNotCompactedAgainOnAnOverflow(t *testing.T) {
	t.Parallel()
	l := segmented(t, 4, func(tokens int) compaction.Compactor {
		return compaction.Compactor{SegmentBudgetTokens: tokens - 100}
	})
	model := &stepModel{steps: []any{refusal{}, answering("never")}}
	result, err := l.run(model, "five", "ok")
	if !models.IsCode(err, models.CodeContextOverflow) || result.Status != core.RunStatusFailed || model.calls() != 1 {
		t.Fatalf("result = %+v, err = %v, %d calls", result, err, model.calls())
	}
	if got := whyOf(l.writer.Record()); len(got) != 5 || got[4] != core.CompactionWhyPastBudget {
		t.Fatalf("compactions = %v, want four closings and one past_budget merge", got)
	}
}

// A merge at a Run's start that finds nothing to merge (one Segment past its
// budget) starts no compaction, so it does not use the Turn's: an overflow
// after it still compacts and the call is sent again.
func TestAnOverflowAfterANoOpMergeStillCompacts(t *testing.T) {
	t.Parallel()
	l := segmented(t, 1, func(tokens int) compaction.Compactor {
		return compaction.Compactor{SegmentBudgetTokens: tokens - 100}
	})
	for i := range 3 {
		l.must(testkit.NewFakeModel(answering(strings.Repeat("y", 800))), fmt.Sprintf("later %d %s", i, strings.Repeat("x", 800)))
	}
	model := &stepModel{steps: []any{refusal{}, answering("fits now")}}
	result, err := l.run(model, "next", "ok")
	if err != nil || result.Status != core.RunStatusCompleted || model.calls() != 2 {
		t.Fatalf("result = %+v, err = %v, %d calls", result, err, model.calls())
	}
	if got := whyOf(l.writer.Record()); len(got) < 2 || got[1] != core.CompactionWhyOverflow {
		t.Fatalf("compactions = %v, want the closing and then an overflow", got)
	}
}

// No Segment can close on this Turn. The provider's refusal is expressed in
// provider tokens while the merge compares estimates at four bytes a token.
func TestOverflowMergeWithNothingToCloseUsesSavedRate(t *testing.T) {
	t.Parallel()
	f := segmentsFixture(t, 2, nil)
	compactCountedStretch(t, f)
	_, total := sizes(f.rec.Segments())
	f.user("next", "keep", 504)
	auto := compaction.AutoCompact(f.rec, compaction.Compactor{Cut: compaction.TailBudget{KeepMessages: 2}})
	prepared, err := auto.PrepareTurn(f.ctx, core.PendingTurn{RunID: "next", Turn: 1, Overflow: true, Refusal: limitedRefusalError{limit: total}})
	if err != nil || !prepared.Changed || len(f.rec.Segments()) != 1 || len(f.rec.Tail()) != 2 {
		t.Fatalf("prepare = %+v, %v, segments %d, tail %d", prepared, err, len(f.rec.Segments()), len(f.rec.Tail()))
	}
}
