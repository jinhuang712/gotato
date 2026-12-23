package compaction

import (
	"context"
	"slices"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

// closeRefused goes on with a, the attempt that began, and closes the first target Messages of r's tail after the provider
// refused the request as too long. It cuts the kept tail off that request, so
// that a Recap is asked for on the cached prefix, and when the provider still
// refuses, moves the cut back along Turn boundaries. What such a cut leaves of
// the target is closed next, in chunks of the size that passed, so the tail
// after the target stays whole. Only when no earlier Turn is left does the
// Segment go without a Recap.
func (c compacting) closeRefused(ctx context.Context, a attempt, r reading, target int) (Result, error) {
	all := r.messages()
	safe := 0
	var done closing
	for left := target; ; {
		var err error
		start := fitCut(r.tail, left, safe)
		if done, err = a.closeChunk(ctx, r, start, left); err != nil {
			return Result{}, err
		}
		cut := done.Compaction.ReplacedMessages
		if left -= cut; left == 0 {
			break
		}
		if cut < start {
			safe = smallerBudget(safe, estimateTokens(r.tail[:cut]))
		}
		// The Segments stay within their budget between two chunks, so the
		// earlier ones do not crowd out the window for the later.
		if done.Result, err = c.mergeAfter(ctx, r, done); err != nil {
			return Result{}, err
		}
		a, r = c.begin(), r.again(c.store)
	}
	done.MessagesBefore, done.TokensBefore = len(all), r.tokens(all)
	return c.mergeAfter(ctx, r, done)
}

// closeChunk closes the first start Messages of r's tail, or as many of them as
// the provider writes a Recap of. When it writes none, all left Messages are
// closed without one.
func (a attempt) closeChunk(ctx context.Context, r reading, start, left int) (closing, error) {
	cut, recap, err := a.retreat(ctx, r, start)
	if err != nil {
		return closing{}, err
	}
	if cut == 0 {
		cut = left
	}
	return a.closeSegment(r, cut, recap)
}

// smallerBudget is the smaller of current, 0 for none, and safe.
func smallerBudget(current, safe int) int {
	if current == 0 {
		return safe
	}
	return min(current, safe)
}

// retreat asks for a Recap of the first start Messages of r's tail, and of
// fewer, back to an earlier Turn each time, while the provider refuses it as
// too long. It returns where the Recap it got ends, or 0 when there is none,
// with why.
func (a attempt) retreat(ctx context.Context, r reading, start int) (int, recapOutcome, error) {
	elapsed := 0.0
	for cut := start; ; {
		trimmed := trimRequest(*a.refused, slices.Concat(flatten(r.segments), r.tail[:cut]))
		recap, err := a.writeRecap(ctx, r.tail[:cut], func(context.Context) (models.ModelRequest, error) { return trimmed, nil })
		if err != nil {
			return 0, recapOutcome{}, err
		}
		elapsed += recap.elapsedMS
		recap.elapsedMS = elapsed
		if recap.failure == "" {
			return cut, recap, nil
		}
		if cut = retreatCut(r.tail, cut); cut == 0 || recap.failure != string(models.CodeContextOverflow) {
			return 0, recap, nil
		}
	}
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

// trimRequest builds a ModelRequest that keeps base's system prompt,
// tools, cache key and sampling, but replaces its Messages with the model-ready
// form of messages and adjusts any message cache breakpoint to the new end.
func trimRequest(base models.ModelRequest, messages []models.Message) models.ModelRequest {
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
