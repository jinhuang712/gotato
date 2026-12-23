package metrics

import (
	"github.com/jinhuang712/gotato/eval/trace"
	"github.com/jinhuang712/gotato/models"
)

// The readings taken from the curves of a trial: one value per request, and
// a number taken from it. A step is a pair of requests in a row, i-1 and i,
// and the step is i.

// contextGrowth is the prompt tokens added per request: the last request's
// input tokens less the first's, over the steps between them. A compaction
// between them lowers it. It is absent with fewer than two requests, or when
// the first or the last does not report its input.
func contextGrowth(requests []trace.Request) *float64 {
	if len(requests) < 2 {
		return nil
	}
	first, last := requests[0].Usage, requests[len(requests)-1].Usage
	if first == nil || last == nil {
		return nil
	}
	return new((float64(last.InputTokens) - float64(first.InputTokens)) / float64(len(requests)-1))
}

// cacheBreaks (D3.C4) is the count of steps whose request read less from
// the cache than the request before it held there, its cache-read plus its
// cache-write tokens, with no compaction mark between the two: the prompt's
// prefix was sent again at full price. It is absent when no step can be
// read: fewer than two requests, or none in a row that report their tokens
// with no compaction between.
func cacheBreaks(tr trace.Trace) *int {
	compacted := compactedSteps(tr.Marks)
	breaks, read := 0, false
	for i := 1; i < len(tr.Requests); i++ {
		prev, cur := tr.Requests[i-1], tr.Requests[i]
		if compacted[i] || prev.Usage == nil || cur.Usage == nil {
			continue
		}
		read = true
		if cur.CacheReadTokens < prev.CacheReadTokens+prev.CacheWriteTokens {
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
// not say which steps Tool Results entered, a request does not report its
// tokens, or the prompt never grew.
func toolResultShare(tr trace.Trace) *float64 {
	compacted := compactedSteps(tr.Marks)
	var results, total float64
	for i := 1; i < len(tr.Requests); i++ {
		prev, cur := tr.Requests[i-1], tr.Requests[i]
		if cur.ToolResultBytes == nil || prev.Usage == nil || cur.Usage == nil {
			return nil
		}
		growth := float64(cur.InputTokens) - float64(prev.InputTokens)
		if compacted[i] || growth <= 0 {
			continue
		}
		total += growth
		if *cur.ToolResultBytes > 0 {
			results += max(growth-float64(prev.OutputTokens), 0)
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

// steadyCacheHitRate is the cache-read share across requests after the cold
// first request (requests[1:]). It is absent when fewer than two requests ran
// or none after the first reports its tokens.
func steadyCacheHitRate(requests []trace.Request) *float64 {
	if len(requests) < 2 {
		return nil
	}
	return cacheHitRate(requests[1:])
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
