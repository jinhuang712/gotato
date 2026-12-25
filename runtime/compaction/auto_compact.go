package compaction

import (
	"context"
	"errors"
	"fmt"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"
)

// AutoCompactor is a core.TurnPreparer that runs a Compactor over one
// SegmentStore. Install it with core.WithExtension next to WithTranscript(s).
//
// Before every model call it asks the Compactor's Trigger whether a compaction
// is due: by default past the ceiling (why: past_ceiling), when the provider
// refused the request as too long (why: overflow), and, on a Run's first Turn,
// past the soft ceiling (why: past_soft_ceiling) and when the Segments are past
// their budget (why: past_budget). Whatever the Trigger says, one is due, as
// past_ceiling, when the Context holds half the bytes its transcript may
// (core.Limits.MaxTranscriptBytes), which images fill long before the window. A
// Turn compacts at most once, whatever the Trigger says: once a compaction or a
// merge has started in it, even one that was dropped. A Turn that is still past
// the ceiling after its compaction ends the Run with an error of
// CodeLimitExceeded; a Turn whose request is still refused ends it with
// CodeContextOverflow.
type AutoCompactor struct {
	store     SegmentStore
	compactor Compactor
	// limits are the compactor's numbers in force.
	limits limits
	// last is the last compaction that closed a Segment, and runs counts the
	// Turns that wrote one, a merge alone too.
	last Result
	runs int
	// turn is the Turn being prepared.
	turn turnKey
	// settled says turn is through with compacting: a compaction or a merge
	// started in it (it emitted compaction_started), whether or not it was
	// written, or its Trigger failed. A check that found nothing to close or
	// merge settles nothing.
	settled bool
}

type turnKey struct {
	run  models.RunID
	turn models.TurnNumber
}

// AutoCompact creates an AutoCompactor that runs c over store.
func AutoCompact(store SegmentStore, c Compactor) *AutoCompactor {
	return &AutoCompactor{store: store, compactor: c, limits: c.inForce()}
}

// PrepareTurn implements core.TurnPreparer. A compaction helps a Run but is
// not a step it needs, so one that cannot be written, or whose part fails or
// panics, is dropped (its Events say so) and the Run goes on, unless the
// Context is still past the ceiling. A Record the compaction refuses, or a Run
// stopped during the compaction, ends the Run.
func (a *AutoCompactor) PrepareTurn(ctx context.Context, pending core.PendingTurn) (core.TurnPrepared, error) {
	if isNilStore(a.store) {
		return core.TurnPrepared{}, nil
	}
	if err := a.compactor.Validate(); err != nil {
		return core.TurnPrepared{}, err
	}
	// [CONTRACT] a Turn compacts at most once: the refusal stands.
	if a.settledIn(pending) {
		return core.TurnPrepared{}, nil
	}
	r := read(a.store)
	why, due, err := a.due(ctx, r, a.turnState(r, pending))
	if err != nil {
		// The Turn does not ask the Trigger again.
		a.settled = true
		a.store.Emit(ctx, core.ExtensionFailed{Header: sessionHeader(a.store), Stage: "compaction_trigger", Code: causeOf(err, models.CodeExtensionFailure)})
	}
	if !due {
		return core.TurnPrepared{}, nil
	}
	// What the Run has staged is written first, so the compaction's Events
	// follow it.
	if err := flushPending(ctx, pending); err != nil {
		return core.TurnPrepared{}, err
	}
	call := a.compacting(pending, why)
	if why == core.CompactionWhyPastBudget {
		// Not past the ceiling, but the Segments are past their budget: a
		// merge that failed before is tried again here.
		merge, err := a.merge(ctx, call)
		return core.TurnPrepared{Changed: merge.Merged}, err
	}
	prepared, dropped, err := a.compact(ctx, call, pending)
	if err != nil || pending.Overflow {
		return prepared, err
	}
	return prepared, a.checkCeiling(prepared, dropped, pending.Request)
}

// settledIn reports whether the Turn of pending, which is the one that
// a.settled speaks of from then on, is through with compacting already.
func (a *AutoCompactor) settledIn(pending core.PendingTurn) bool {
	if key := (turnKey{pending.RunID, pending.Turn}); key != a.turn {
		a.turn, a.settled = key, false
	}
	return a.settled
}

// turnState is what the Trigger is told before pending's model call, for the
// Context r.
func (a *AutoCompactor) turnState(r reading, pending core.PendingTurn) TurnState {
	state := TurnState{
		Run: pending.RunID, Turn: pending.Turn, Overflow: pending.Overflow,
		CeilingTokens: a.limits.ceiling, SoftCeilingTokens: a.limits.soft,
		BudgetTokens: r.rate.estimated(a.limits.budget),
	}
	// The default Trigger reads Tokens only against a ceiling or a soft one,
	// so with neither the Context is not sized; any other Trigger may read it.
	if _, ceilingOnly := a.compactor.trigger().(CeilingTrigger); a.limits.ceiling > 0 || a.limits.soft > 0 || !ceilingOnly {
		state.Tokens = r.size(pending.Request)
	}
	if pending.Turn == 1 {
		state.SegmentTokens = r.segmentTokens()
	}
	return state
}

// checkCeiling returns an error of CodeLimitExceeded when the Context is still
// past the ceiling after the Turn's compaction.
func (a *AutoCompactor) checkCeiling(prepared core.TurnPrepared, dropped bool, request models.ModelRequest) error {
	ceiling := a.limits.ceiling
	// A compaction clears the usage of the Messages it keeps, so the Context
	// is estimated afresh.
	fresh := read(a.store).estimate(request)
	if ceiling == 0 || fresh <= ceiling {
		return nil
	}
	why := "the Context is still past the ceiling after its compaction"
	switch {
	case dropped:
		why = "the Context is past the ceiling and its compaction failed"
	case !prepared.Changed:
		why = "the Context is past the ceiling and there is nothing to compact"
	}
	return models.ErrorOf(models.CodeLimitExceeded, fmt.Sprintf("%s (about %d tokens, ceiling %d)", why, fresh, ceiling))
}

// due says whether a compaction of the Context r is due, and why: as the
// Trigger says, and past the bytes of a Context whatever it says. err is the
// Trigger's failure, which leaves the bytes to decide.
func (a *AutoCompactor) due(ctx context.Context, r reading, state TurnState) (why core.CompactionWhy, due bool, err error) {
	why, due, err = a.triggered(ctx, state)
	if closes := err == nil && due && why != core.CompactionWhyPastBudget; !closes && a.compactor.pastBytes(r) {
		return core.CompactionWhyPastCeiling, true, err
	}
	return why, due && err == nil, err
}

// triggered asks the Trigger. One that panics, or says a compaction is due
// without saying why, is an error.
func (a *AutoCompactor) triggered(ctx context.Context, state TurnState) (why core.CompactionWhy, due bool, err error) {
	trigger := a.compactor.trigger()
	err = guardPanic("Trigger", func() { why, due = trigger.Due(ctx, state) })
	if err == nil && due && why == "" {
		err = fmt.Errorf("%w: the Trigger says a compaction is due and not why", ErrBadPart)
	}
	return why, due, err
}

// compact closes a Segment before the model call, once per Turn. dropped says
// the compaction was attempted and could not be written.
func (a *AutoCompactor) compact(ctx context.Context, call compacting, pending core.PendingTurn) (prepared core.TurnPrepared, dropped bool, err error) {
	result, err := call.run(ctx)
	// A compaction that was dropped counts as the Turn's; one that found
	// nothing to close does not.
	a.settled = a.settled || err != nil || result.Replaced
	if err != nil {
		if ctx.Err() != nil {
			return prepared, false, err
		}
		return prepared, true, nil
	}
	if result.Replaced {
		a.last = result
		a.runs++
		// The request is shorter now, also when the merge after it failed: the
		// provider says whether it fits.
		return core.TurnPrepared{Changed: true}, false, nil
	}
	// Nothing to close, but the Segments may still pass their budget.
	merge, err := a.merge(ctx, call)
	if err != nil {
		return prepared, false, err
	}
	return core.TurnPrepared{Changed: merge.Merged}, false, overflowMergeError(pending, merge)
}

// merge merges the oldest Segments when they pass their budget, with no Segment
// closed first. A merge that fails leaves them as they are and the Run goes on.
func (a *AutoCompactor) merge(ctx context.Context, call compacting) (MergeResult, error) {
	r := read(a.store)
	merge, err := call.mergeOldest(ctx, r, r.rate.estimated(call.limits.budget))
	a.settled = a.settled || merge.started()
	if merge.Merged {
		a.runs++
	}
	return merge, err
}

// compacting is the compaction before pending's model call.
func (a *AutoCompactor) compacting(pending core.PendingTurn, why core.CompactionWhy) compacting {
	call := compacting{
		Compactor: a.compactor, store: a.store, limits: a.limits, why: why,
		keepLastTurn: true, inRun: pending.RunID, cacheKey: pending.Request.CacheKey,
	}
	if pending.Turn == 1 {
		call.currentRun = pending.RunID
	}
	if !pending.Overflow && why != core.CompactionWhyOverflow {
		// A Recap read from the request the Run is about to send is read from
		// the provider's cache.
		call.context = func(context.Context) (models.ModelRequest, error) { return pending.Request, nil }
		return call
	}
	// That request is the one just refused, and a Recap is asked for with what
	// fits of it. Its room is what the refusal leaves, so no Recap has a say in
	// the budget.
	call.refused = &pending.Request
	call.limits.fixed = true
	if limit := refusalLimit(pending.Refusal); pending.Overflow && limit > 0 {
		call.limits.budget = min(call.limits.budget, limit)
	}
	return call
}

// overflowMergeError returns an error of CodeContextOverflow when pending was
// refused as too long, nothing was closed and merge could not be written.
func overflowMergeError(pending core.PendingTurn, merge MergeResult) error {
	if pending.Overflow && merge.Error != "" {
		// A merge that could not be written leaves the far past as it was:
		// the caller is told, not left with a request that is refused again.
		return models.ErrorOf(models.CodeContextOverflow,
			fmt.Sprintf("the provider refused the request as too long, the Segments alone pass their limit (about %d tokens, limit %d), and merging the oldest failed, so nothing was merged: %s",
				merge.SegmentTokens, merge.BudgetTokens, merge.Error))
	}
	return nil
}

// flushPending writes what the Run has staged, if it can.
func flushPending(ctx context.Context, pending core.PendingTurn) error {
	if pending.Flush != nil {
		return pending.Flush(ctx)
	}
	return nil
}

// refusalLimit returns the limit in tokens that the error refusing a request
// names, or 0 when it names none. wire.Error reads it from the
// provider's wording (ContextLimit).
func refusalLimit(refusal error) int {
	var named interface{ ContextLimit() int }
	if refusal != nil && errors.As(refusal, &named) {
		return max(named.ContextLimit(), 0)
	}
	return 0
}

// Last returns the most recent automatic compaction that closed a Segment, and
// how many Turns compacted: a merge alone is a compaction too, with no Result.
func (a *AutoCompactor) Last() (Result, int) { return a.last, a.runs }

// PendingFor reports whether the next Run compacts the Session before it sends
// its first request, and why, as the Trigger says for a Run's first Turn. It
// counts request, the one the next model call would send, whose instruction and
// tools count toward the size as they do before a model call. A merge of
// Segments past their budget is not pending.
func (a *AutoCompactor) PendingFor(request models.ModelRequest) (core.CompactionWhy, bool) {
	if isNilStore(a.store) {
		return "", false
	}
	r := read(a.store)
	why, due, _ := a.due(context.Background(), r, a.turnState(r, core.PendingTurn{Turn: 1, Request: request}))
	if !due || why == core.CompactionWhyPastBudget {
		return "", false
	}
	return why, true
}

// CeilingTokens returns the size, in the provider's tokens, past which a
// Session compacts first (CompactPolicy.EffectiveCeilingTokens); 0 means that
// no number of tokens makes it.
func (a *AutoCompactor) CeilingTokens() int { return a.limits.ceiling }

// SegmentBudgetTokens returns the most the Segments together may hold before
// the oldest are merged, in estimated tokens: the policy's budget at the rate
// the provider last counted. A budget a Recap suggested is not in it, since it
// holds for one compaction alone.
func (a *AutoCompactor) SegmentBudgetTokens() int {
	if isNilStore(a.store) {
		return a.limits.budget
	}
	return read(a.store).rate.estimated(a.limits.budget)
}

// describe fills in what report says of the compaction of the next Run, which
// sends request.
func describe(a *AutoCompactor, report *record.Report, request models.ModelRequest) {
	_, report.CompactionPending = a.PendingFor(request)
	report.CompactCeilingTokens, report.CompactSoftCeilingTokens = a.limits.ceiling, a.limits.soft
	report.WindowTokens, report.SegmentBudgetTokens = a.limits.window, a.SegmentBudgetTokens()
}

// AutoCompactor implements this Extension, which the compiler checks here.
var _ core.TurnPreparer = (*AutoCompactor)(nil)
