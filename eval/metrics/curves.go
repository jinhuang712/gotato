package metrics

import (
	"slices"

	"github.com/jinhuang712/gotato/eval/trace"
	"github.com/jinhuang712/gotato/models"
)

// The readings taken from the curves of a trial: one value per request, and
// a number taken from it. A request that names no tokens, such as one whose
// reply was cut off, is passed over, so the request before it and the one after
// it are neighbors.

// step is two neighbors among the requests of a trial that name their tokens.
type step struct {
	prev, cur models.Usage
	// results is the bytes of the Tool Results that entered between the two,
	// nil when the trace does not say.
	results *int
	// compacted says that a compaction came between the two.
	compacted bool
}

// stepsOf are the steps of tr, in order.
func stepsOf(tr trace.Trace) []step {
	compacted := compactedSteps(tr.Marks)
	var steps []step
	var prev *models.Usage
	between := step{results: new(0)}
	for i, r := range tr.Requests {
		between.compacted = between.compacted || compacted[i]
		between.results = sumOf(between.results, r.ToolResultBytes)
		if !reported(r) {
			continue
		}
		if prev != nil {
			between.prev, between.cur = *prev, *r.Usage
			steps = append(steps, between)
		}
		prev, between = r.Usage, step{results: new(0)}
	}
	return steps
}

// sumOf is a and b together, or nil when one of them is not known.
func sumOf(a, b *int) *int {
	if a == nil || b == nil {
		return nil
	}
	return new(*a + *b)
}

// contextGrowth is the prompt tokens added per step: the last request's
// input tokens less the first's, over the steps between them. A compaction
// between them lowers it. It is absent when there is no step.
func contextGrowth(tr trace.Trace) *float64 {
	steps := stepsOf(tr)
	if len(steps) == 0 {
		return nil
	}
	first, last := steps[0].prev, steps[len(steps)-1].cur
	return new((float64(last.InputTokens) - float64(first.InputTokens)) / float64(len(steps)))
}

// cacheBreaks (D3.C4) is the count of steps whose request read less from
// the cache than the request before it held there, its cache-read plus its
// cache-write tokens, with no compaction between the two: the prompt's
// prefix was sent again at full price. It is absent when no step can be
// read: there is none, or a compaction is in each.
func cacheBreaks(tr trace.Trace) *int {
	breaks, read := 0, false
	for _, s := range stepsOf(tr) {
		if s.compacted {
			continue
		}
		read = true
		if s.cur.CacheReadTokens < s.prev.CacheReadTokens+s.prev.CacheWriteTokens {
			breaks++
		}
	}
	if !read {
		return nil
	}
	return &breaks
}

// toolResultShare (D3.C6) estimates the share of the prompt's growth that
// is Tool Results. Over the steps without a compaction between, the growth
// of a step is its request's input tokens less the request before's, where
// it grew. At a step that Tool Results entered, the part that is theirs is
// that growth less the output tokens of the reply before, which the
// conversation took in too, where that is positive. The share is the sum of
// those parts over the sum of the growths. It is absent when the trace does
// not say which steps Tool Results entered, or the prompt never grew.
func toolResultShare(tr trace.Trace) *float64 {
	var results, total float64
	for _, s := range stepsOf(tr) {
		if s.results == nil {
			return nil
		}
		growth := float64(s.cur.InputTokens) - float64(s.prev.InputTokens)
		if s.compacted || growth <= 0 {
			continue
		}
		total += growth
		if *s.results > 0 {
			results += max(growth-float64(s.prev.OutputTokens), 0)
		}
	}
	if total == 0 {
		return nil
	}
	return new(results / total)
}

// peakContextTokens is the largest prompt of a request, absent when no request
// reports its tokens.
func peakContextTokens(requests []trace.Request) *int {
	peak, seen := uint64(0), false
	for _, r := range requests {
		if r.Usage != nil {
			peak, seen = max(peak, r.InputTokens), true
		}
	}
	if !seen {
		return nil
	}
	return new(int(peak))
}

// cacheHitRate is the cache-read tokens over the input tokens, summed over
// the requests that report their tokens. It is absent when none does, or when
// they hold no input.
func cacheHitRate(requests []trace.Request) *float64 {
	var sum models.Usage
	for _, r := range requests {
		if r.Usage != nil {
			sum = sum.Add(*r.Usage)
		}
	}
	if sum.InputTokens == 0 {
		return nil
	}
	return new(float64(sum.CacheReadTokens) / float64(sum.InputTokens))
}

// steadyCacheHitRate is the cache-read share across the requests after the
// first that names its tokens, whose cache was cold. It is absent when none
// after it does.
func steadyCacheHitRate(requests []trace.Request) *float64 {
	first := slices.IndexFunc(requests, reported)
	return cacheHitRate(requests[first+1:])
}

// CacheShare is the share of each request's prompt read from the cache: its
// cache-read tokens over its input tokens. A request that does not report its
// tokens, or holds no input, has no share, and its value is absent (nil).
func CacheShare(requests []trace.Request) []*float64 {
	out := make([]*float64, len(requests))
	for i, r := range requests {
		if r.Usage != nil && r.InputTokens > 0 {
			out[i] = new(float64(r.CacheReadTokens) / float64(r.InputTokens))
		}
	}
	return out
}

// ToolResultBytes sums new result bytes at each model request. Counting a
// result only on entry avoids counting it again at every later Turn.
func ToolResultBytes(requests []trace.Request) *int {
	if len(requests) == 0 {
		return nil
	}
	total := 0
	for _, r := range requests {
		if r.ToolResultBytes == nil {
			return nil
		}
		total += *r.ToolResultBytes
	}
	return &total
}
