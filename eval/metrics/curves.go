package metrics

import "github.com/jinhuang712/gotato/eval/trace"

// The readings taken from the curves of a trial: one value per request, and
// a number taken from it. A step is a pair of requests in a row, i-1 and i,
// and the step is i.

// ContextGrowth is the prompt tokens added per request: the last request's
// input tokens less the first's, over the steps between them. A compaction
// between them lowers it. It is absent with fewer than two requests, or when
// the first or the last does not report its input.
func ContextGrowth(requests []trace.Request) *float64 {
	if len(requests) < 2 {
		return nil
	}
	first, last := requests[0].InputTokens, requests[len(requests)-1].InputTokens
	if first == nil || last == nil {
		return nil
	}
	growth := (float64(*last) - float64(*first)) / float64(len(requests)-1)
	return &growth
}

// CacheBreaks (D3.C4) is the count of steps whose request read less from
// the cache than the request before it held there, its cache-read plus its
// cache-write tokens, with no compaction mark between the two: the prompt's
// prefix was sent again at full price. It is absent when no step can be
// read: fewer than two requests, or none in a row that report their cache
// tokens with no compaction between.
func CacheBreaks(tr trace.Trace) *int {
	compacted := compactedSteps(tr.Marks)
	breaks, read := 0, false
	for i := 1; i < len(tr.Requests); i++ {
		prev, cur := tr.Requests[i-1], tr.Requests[i]
		if compacted[i] || prev.CacheReadTokens == nil || prev.CacheWriteTokens == nil || cur.CacheReadTokens == nil {
			continue
		}
		read = true
		if *cur.CacheReadTokens < *prev.CacheReadTokens+*prev.CacheWriteTokens {
			breaks++
		}
	}
	if !read {
		return nil
	}
	return &breaks
}

// ToolResultShare (D3.C6) estimates the share of the prompt's growth that
// is Tool Results. Over the steps without a compaction between, the growth
// of a step is its request's input tokens less the request before's, where
// it grew. At a step that Tool Results entered, the part that is theirs is
// that growth less the output tokens of the reply before, which the
// conversation took in too, where that is positive. The share is the sum of
// those parts over the sum of the growths. It is absent when the trace does
// not say which steps Tool Results entered, a request does not report its
// input or output, or the prompt never grew.
func ToolResultShare(tr trace.Trace) *float64 {
	compacted := compactedSteps(tr.Marks)
	var results, total float64
	for i := 1; i < len(tr.Requests); i++ {
		prev, cur := tr.Requests[i-1], tr.Requests[i]
		if cur.ToolResultBytes == nil || prev.InputTokens == nil || cur.InputTokens == nil || prev.OutputTokens == nil {
			return nil
		}
		growth := float64(*cur.InputTokens) - float64(*prev.InputTokens)
		if compacted[i] || growth <= 0 {
			continue
		}
		total += growth
		if *cur.ToolResultBytes > 0 {
			results += max(growth-float64(*prev.OutputTokens), 0)
		}
	}
	if total == 0 {
		return nil
	}
	share := results / total
	return &share
}

// compactedSteps is the steps with a compaction mark between their two
// requests.
func compactedSteps(marks []trace.Mark) map[int]bool {
	steps := map[int]bool{}
	for _, m := range marks {
		if m.Kind == trace.MarkCompaction {
			steps[m.Before] = true
		}
	}
	return steps
}

// Spend is the dollars spent up to and with each request, at the trace's
// rates: the curve whose last value is Cost. A Recap is spent with the
// request its compaction came before, or with the last when none came after.
// It is absent when Cost is.
func Spend(tr trace.Trace) []float64 {
	if Cost(tr) == nil || len(tr.Requests) == 0 {
		return nil
	}
	recaps := make([]float64, len(tr.Requests))
	for _, m := range tr.Marks {
		recaps[min(max(m.Before, 0), len(recaps)-1)] += recapCost(m, *tr.Env.Rates)
	}
	out := make([]float64, len(tr.Requests))
	total := 0.0
	for i, r := range tr.Requests {
		total += requestCost(r, *tr.Env.Rates) + recaps[i]
		out[i] = total
	}
	return out
}

// CacheShare is the share of each request's prompt read from the cache: its
// cache-read tokens over its input tokens. A request that does not report
// both, or holds no input, has no share, and its value is absent (nil).
func CacheShare(requests []trace.Request) []*float64 {
	out := make([]*float64, len(requests))
	for i, r := range requests {
		if r.InputTokens == nil || r.CacheReadTokens == nil || *r.InputTokens == 0 {
			continue
		}
		share := float64(*r.CacheReadTokens) / float64(*r.InputTokens)
		out[i] = &share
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

// CompactionTokensRemoved sums the signed changes in estimated message
// tokens at closes and merges. An older trace without sizes has no reading.
func CompactionTokensRemoved(marks []trace.Mark) *int {
	total, measured := 0, false
	for _, m := range marks {
		if m.Kind != trace.MarkCompaction {
			continue
		}
		if m.TokensBefore == 0 {
			return nil
		}
		total += m.TokensBefore - m.TokensAfter
		measured = true
	}
	if !measured {
		return nil
	}
	return &total
}
