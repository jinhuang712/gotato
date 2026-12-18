package compaction

import (
	"context"
	"slices"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

// closeOverflow handles a compaction triggered by a provider overflow refusal.
// Rather than skipping the Recap, it strips the kept tail (and, if the provider
// still refuses the Recap as too long, retreats the cut geometrically along
// Turn boundaries) so the Recap runs on the warm cached prefix. When a retreat
// closes only part of stretch[:target], it continues closing the remaining
// pre-tail in safe chunks so stretch[target:] stays intact at the end. Only
// when no earlier Turn remains does it fall back to a mechanical Segment.
func (call compactCall) closeOverflow(ctx context.Context, store SegmentStore, all, stretch []models.Message, target int) (Result, error) {
	initialMessages, initialTokens := len(all), scaleTokens(estimateTokens(all), savedTokenRate(store, stretch))
	state := overflowState{remaining: target}
	for chunk := 0; state.remaining > 0; chunk++ {
		if chunk > 0 {
			call.started = time.Now()
			store.Emit(core.CompactionStarted{Header: sessionHeader(store), Why: call.why})
			stretch = store.Tail()
			all = slices.Concat(flatten(store.Segments()), stretch)
		}
		done, err := call.closeOverflowChunk(ctx, store, all, stretch, &state)
		if err != nil {
			return Result{}, err
		}
		if done {
			break
		}
	}
	state.last.MessagesBefore, state.last.TokensBefore = initialMessages, initialTokens
	return call.mergeAfterClose(ctx, store, state.budget, state.last)
}

type overflowState struct {
	remaining     int
	learnedBudget int
	last          Result
	budget        int
}

func (call *compactCall) closeOverflowChunk(ctx context.Context, store SegmentStore, all, stretch []models.Message, state *overflowState) (done bool, err error) {
	prefix := all[:len(all)-len(stretch)]
	startCut := fitCut(stretch, state.remaining, state.learnedBudget)
	attemptCut, recap, err := call.retreatRecap(ctx, store, prefix, stretch, startCut)
	if err != nil {
		return false, err
	}
	if attemptCut == 0 {
		state.last, state.budget, err = call.closeSegment(store, all, stretch, state.remaining, recap)
		return true, err
	}
	if attemptCut < startCut {
		state.learnedBudget = updateSafeBudget(state.learnedBudget, estimateTokens(stretch[:attemptCut]))
	}
	state.last, state.budget, err = call.closeSegment(store, all, stretch, attemptCut, recap)
	if err != nil {
		return false, err
	}
	state.remaining -= attemptCut
	if state.remaining > 0 {
		// Keep accumulated Segments within budget so earlier chunks do not
		// crowd out the window for later chunks.
		state.last, err = call.mergeAfterClose(ctx, store, state.budget, state.last)
	}
	return false, err
}

func updateSafeBudget(current, safe int) int {
	if current == 0 || safe < current {
		return safe
	}
	return current
}

// retreatRecap asks for a Recap on prefix + stretch[:start], tightening the
// output limit and retreating geometrically along Turn boundaries when the
// provider refuses the Recap as too long. It returns (cut, recap, nil) when a
// Recap succeeded at cut, or (0, recap, nil) when no earlier Turn fits or the
// Recap failed for a non-overflow reason.
func (call compactCall) retreatRecap(ctx context.Context, store SegmentStore, prefix, stretch []models.Message, start int) (int, recapOutcome, error) {
	overflowCtx := withOverflowRecap(ctx)
	totalRecapMS := 0.0
	for attempt := start; attempt > 0; {
		trimmed := trimOverflowRequest(*call.overflowRequest, slices.Concat(prefix, stretch[:attempt]))
		tryCall := call
		tryCall.context = func(context.Context) (models.ModelRequest, error) { return trimmed, nil }
		recap, err := writeRecap(overflowCtx, store, tryCall, stretch[:attempt], call.why)
		if err != nil {
			return 0, recapOutcome{}, err
		}
		totalRecapMS += recap.elapsedMS
		recap.elapsedMS = totalRecapMS
		if recap.failure == "" {
			return attempt, recap, nil
		}
		if recap.failure != string(models.CodeContextOverflow) {
			return 0, recap, nil
		}
		next := retreatCut(stretch, attempt)
		if next == 0 {
			return 0, recap, nil
		}
		attempt = next
	}
	return 0, recapOutcome{}, nil
}

// retreatCut moves a compaction cut earlier within stretch[:attempt] by about
// half its estimated tokens, aligned to a Turn boundary. It returns 0 when no
// earlier Turn boundary exists.
func retreatCut(stretch []models.Message, attempt int) int {
	if attempt <= 1 {
		return 0
	}
	target := estimateTokens(stretch[:attempt]) / 2
	tokens, best := 0, 0
	for i := 1; i < attempt; i++ {
		tokens += estimateTokens(stretch[i-1 : i])
		if stretch[i].Role == models.RoleToolResult {
			continue
		}
		if best == 0 || tokens <= target {
			best = i
		}
		if tokens >= target {
			break
		}
	}
	return best
}

// fitCut returns the largest Turn boundary <= limit whose estimated tokens fit
// in budget, or the smallest valid Turn boundary <= limit when even the first
// Turn exceeds budget.
func fitCut(stretch []models.Message, limit, budget int) int {
	if budget <= 0 || estimateTokens(stretch[:limit]) <= budget {
		return limit
	}
	tokens, best := 0, 0
	for i := 1; i <= limit; i++ {
		tokens += estimateTokens(stretch[i-1 : i])
		if i < limit && stretch[i].Role == models.RoleToolResult {
			continue
		}
		if best == 0 || tokens <= budget {
			best = i
		}
		if tokens >= budget {
			break
		}
	}
	return best
}

// trimOverflowRequest builds a ModelRequest that keeps base's system prompt,
// tools, cache key and sampling, but replaces its Messages with the model-ready
// form of messages and adjusts any message cache breakpoint to the new end.
func trimOverflowRequest(base models.ModelRequest, messages []models.Message) models.ModelRequest {
	req := base
	req.Messages = core.ForModel(messages)
	req.CacheBreakpoints = trimBreakpoints(base.CacheBreakpoints, len(req.Messages))
	return req
}

func trimBreakpoints(src []models.CacheBreakpoint, n int) []models.CacheBreakpoint {
	if len(src) == 0 {
		return nil
	}
	out := make([]models.CacheBreakpoint, 0, len(src))
	for _, bp := range src {
		if bp.After == models.CacheAnchorAfterMessage {
			if n == 0 {
				continue
			}
			bp.Index = n - 1
		}
		out = append(out, bp)
	}
	return out
}
