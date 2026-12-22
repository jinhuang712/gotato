package compaction

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

// AutoCompactor is a core.TurnPreparer that runs a Compactor over one
// SegmentStore. Install it with core.WithExtension next to WithTranscript(s).
//
// Before every model call it asks the Compactor's Trigger whether a compaction
// is due: by default past the ceiling (why: past_ceiling), when the provider
// refused the request as too long (why: overflow), and, on a Run's first Turn,
// past the soft ceiling (why: past_soft_ceiling) and when the Segments are past
// their budget (why: past_budget). A Turn compacts at
// most once, whatever the Trigger says: once a compaction or a merge has
// started in it, even one that was dropped. A Turn that is still past the
// ceiling after its compaction ends the Run with an error of
// CodeLimitExceeded; a Turn whose request is still refused ends it with
// CodeContextOverflow.
type AutoCompactor struct {
	store     SegmentStore
	compactor Compactor
	last      Result
	runs      int
	// turn is the Turn being prepared.
	turn turnKey
	// started says a compaction or a merge started in turn (it emitted
	// compaction_started), whether or not it was written. A check that found
	// nothing to close or merge did not start one.
	started bool
}

type turnKey struct {
	run  models.RunID
	turn models.TurnNumber
}

// AutoCompact creates an AutoCompactor that runs c over store.
func AutoCompact(store SegmentStore, c Compactor) *AutoCompactor {
	return &AutoCompactor{store: store, compactor: c}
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
	if key := (turnKey{pending.RunID, pending.Turn}); key != a.turn {
		a.turn, a.started = key, false
	}
	if a.started {
		// [CONTRACT] a Turn compacts at most once (specs/compaction.md): the refusal stands.
		return core.TurnPrepared{}, nil
	}
	ceiling := a.CeilingTokens()
	why, due := a.due(ctx, a.turnState(pending, ceiling))
	if !due {
		return core.TurnPrepared{}, nil
	}
	if why == core.CompactionWhyPastBudget {
		// Not past the ceiling, but the Segments are past their budget: a
		// merge that failed before is tried again here.
		return a.mergeOnly(ctx, pending, why)
	}
	prepared, dropped, err := a.compact(ctx, pending, why)
	if err != nil || pending.Overflow || ceiling <= 0 {
		return prepared, err
	}
	return prepared, a.checkCeiling(prepared, dropped, pending.Request, ceiling)
}

// turnState is the TurnState the Trigger is asked about before pending's model
// call.
func (a *AutoCompactor) turnState(pending core.PendingTurn, ceiling int) TurnState {
	segments := a.store.Segments()
	tail := a.store.Tail()
	state := TurnState{
		Run: pending.RunID, Turn: pending.Turn, Overflow: pending.Overflow,
		CeilingTokens: ceiling, SoftCeilingTokens: max(a.compactor.SoftCeilingTokens, 0),
		BudgetTokens: a.compactor.segmentBudget(a.store, tail),
	}
	// The default Trigger reads Tokens only against a ceiling or a soft one,
	// so with neither the Context is not sized; any other Trigger may read it.
	if _, ceilingOnly := a.compactor.trigger().(CeilingTrigger); ceiling > 0 || state.SoftCeilingTokens > 0 || !ceilingOnly {
		state.Tokens = a.size(slices.Concat(flatten(segments), tail), pending.Request)
	}
	if pending.Turn == 1 {
		// Sized as a merge sizes them, one Segment at a time.
		for _, segment := range segments {
			state.SegmentTokens += estimateTokens(segment.Messages)
		}
	}
	return state
}

// segmentBudget expresses the Segments' budget in estimated tokens.
func (p CompactPolicy) segmentBudget(store SegmentStore, tail []models.Message) int {
	return atRate(p.effectiveBudget(), tokenRateFor(store, tail))
}

// checkCeiling returns an error of CodeLimitExceeded when the Context is still
// past the ceiling after the Turn's compaction.
func (a *AutoCompactor) checkCeiling(prepared core.TurnPrepared, dropped bool, request models.ModelRequest, ceiling int) error {
	// A compaction clears the usage of the Messages it keeps, so the Context
	// is estimated afresh at the rate saved in the compaction history.
	fresh := a.estimate(contextOf(a.store, a.store.Segments()), request)
	if fresh <= ceiling {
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

// due asks the Trigger. One that panics, or says a compaction is due without
// saying why, drops the Turn's compaction: an extension_failed Event says so and
// the Run goes on.
func (a *AutoCompactor) due(ctx context.Context, state TurnState) (why core.CompactionWhy, due bool) {
	trigger := a.compactor.trigger()
	err := guardPanic("Trigger", func() { why, due = trigger.Due(ctx, state) })
	if err == nil && due && why == "" {
		err = fmt.Errorf("%w: the Trigger says a compaction is due and not why", ErrBadPart)
	}
	if err == nil {
		return why, due
	}
	a.started = true
	a.store.Emit(core.ExtensionFailed{Header: sessionHeader(a.store), Stage: "compaction_trigger", Code: causeOf(err)})
	return "", false
}

// compact closes a Segment before the model call, once per Turn. dropped says
// the compaction was attempted and could not be written.
func (a *AutoCompactor) compact(ctx context.Context, pending core.PendingTurn, why core.CompactionWhy) (prepared core.TurnPrepared, dropped bool, err error) {
	// What the Run has staged is written first, so the compaction's Events
	// follow it.
	if err := flushPending(ctx, pending); err != nil {
		return prepared, false, err
	}
	call := a.compactCall(pending, why)
	result, err := runCompact(ctx, a.store, call)
	// A compaction that was dropped counts as the Turn's; one that found
	// nothing to close does not.
	a.started = err != nil || result.Replaced
	if err != nil {
		if ctx.Err() != nil {
			return prepared, false, err
		}
		return prepared, true, nil
	}
	if result.Replaced {
		a.last = result
		a.runs++
	}
	prepared.Changed = result.Replaced
	merge := result.Merge
	if !result.Replaced {
		// Nothing to close, but the Segments may still pass their budget.
		budget := call.segmentBudget(a.store, a.store.Tail())
		merged, err := merging{store: a.store, c: call.Compactor, why: why, cacheKey: call.cacheKey}.oldest(ctx, budget)
		a.started = a.started || merged.Merged || merged.Error != ""
		if err != nil {
			return prepared, false, err
		}
		merge = &merged
		prepared.Changed = merged.Merged
	}
	return prepared, false, overflowMergeError(pending, merge)
}

// compactCall is the compactCall of the compaction before pending's model call.
func (a *AutoCompactor) compactCall(pending core.PendingTurn, why core.CompactionWhy) compactCall {
	call := compactCall{Compactor: a.compactor, why: why, keepLastTurn: true, run: pending.RunID, cacheKey: pending.Request.CacheKey}
	// A Recap read from the request the Run is about to send is read from
	// the provider's cache. On an overflow that request is the one just
	// refused, so we hand it to closeOverflow to strip the kept tail (and
	// retreat the cut if needed) instead of sending the refused request as-is.
	if !pending.Overflow && why != core.CompactionWhyOverflow {
		call.context = func(context.Context) (models.ModelRequest, error) { return pending.Request, nil }
	} else {
		req := pending.Request
		call.overflowRequest = &req
	}
	if pending.Turn == 1 {
		call.currentRun = pending.RunID
	}
	// Keep an automatic budget distinct from a fixed one until the Recap
	// returns. Overflow recovery always uses the mechanical budget.
	if call.overflowRequest != nil {
		call.SegmentBudgetTokens = a.compactor.effectiveBudget()
		if limit := refusalLimit(pending.Refusal); pending.Overflow && limit > 0 {
			call.SegmentBudgetTokens = min(call.SegmentBudgetTokens, limit)
		}
	}
	return call
}

// overflowMergeError returns an error of CodeContextOverflow when pending was
// refused as too long and merge could not be written.
func overflowMergeError(pending core.PendingTurn, merge *MergeResult) error {
	if pending.Overflow && merge != nil && merge.Error != "" {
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

// mergeOnly merges the oldest Segments when they pass their budget, with no
// Segment to close. A merge that fails leaves them as they are and the Run goes
// on.
func (a *AutoCompactor) mergeOnly(ctx context.Context, pending core.PendingTurn, why core.CompactionWhy) (core.TurnPrepared, error) {
	if err := flushPending(ctx, pending); err != nil {
		return core.TurnPrepared{}, err
	}
	budget := a.compactor.segmentBudget(a.store, a.store.Tail())
	merge, err := merging{store: a.store, c: a.compactor, why: why, cacheKey: pending.Request.CacheKey}.oldest(ctx, budget)
	// A merge that found nothing to merge did not start one.
	a.started = merge.Merged || merge.Error != ""
	return core.TurnPrepared{Changed: merge.Merged}, err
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

// Last returns the most recent automatic compaction and how many happened.
func (a *AutoCompactor) Last() (Result, int) { return a.last, a.runs }

// PendingFor reports whether the next Run compacts the Session before it sends
// its first request, because the Session's size is past the ceiling or the
// soft ceiling, and why. It counts request, the one the next model call would
// send, whose instruction and tools count toward the size as they do before a
// model call. A merge of Segments past their budget is not pending.
func (a *AutoCompactor) PendingFor(request models.ModelRequest) (core.CompactionWhy, bool) {
	ceiling, soft := a.CeilingTokens(), max(a.compactor.SoftCeilingTokens, 0)
	if isNilStore(a.store) || (ceiling <= 0 && soft <= 0) {
		return "", false
	}
	tail := a.store.Tail()
	state := TurnState{
		Turn: 1, CeilingTokens: ceiling, SoftCeilingTokens: soft, BudgetTokens: a.compactor.segmentBudget(a.store, tail),
		Tokens: a.size(slices.Concat(flatten(a.store.Segments()), tail), request),
	}
	trigger := a.compactor.trigger()
	var why core.CompactionWhy
	var due bool
	if err := guardPanic("Trigger", func() { why, due = trigger.Due(context.Background(), state) }); err != nil {
		return "", false
	}
	if !due || why == core.CompactionWhyPastBudget {
		return "", false
	}
	return why, true
}

// CeilingTokens returns the estimated-token size past which a Session compacts
// first (CompactPolicy.EffectiveCeilingTokens); 0 means this trigger is off.
func (a *AutoCompactor) CeilingTokens() int { return a.compactor.EffectiveCeilingTokens() }

// SegmentBudgetTokens returns the most the Segments together may hold before
// the oldest are merged, in estimated tokens: the policy's budget at the rate
// the provider last counted. A budget a Recap suggested is not in it, since it
// holds for one compaction alone.
func (a *AutoCompactor) SegmentBudgetTokens() int {
	if isNilStore(a.store) {
		return a.compactor.effectiveBudget()
	}
	return a.compactor.segmentBudget(a.store, a.store.Tail())
}

// size is the Context's size in tokens: the input and output tokens the last
// model call reported, plus what came after it at the rate of that count
// (tailTokens). With no reported usage it estimates the whole request at the
// last saved rate.
func (a *AutoCompactor) size(messages []models.Message, request models.ModelRequest) int {
	for i, message := range slices.Backward(messages) {
		usage := message.Usage
		if message.Role == models.RoleAssistant && usage.InputTokens+usage.OutputTokens > 0 {
			sent := requestBytes(request) + messagesBytes(messages[:i])
			return int(usage.InputTokens+usage.OutputTokens) + tailTokens(messagesBytes(messages[i+1:]), int(usage.InputTokens), sent)
		}
	}
	return a.estimate(messages, request)
}

// estimate sizes the request at the rate saved in the compaction history.
func (a *AutoCompactor) estimate(messages []models.Message, request models.ModelRequest) int {
	return scaleTokens(contextTokens(messages, request), tokenRateFor(a.store, nil))
}

// AutoCompactor implements this Extension, which the compiler checks here.
var _ core.TurnPreparer = (*AutoCompactor)(nil)
