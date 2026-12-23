package main

import (
	"github.com/jinhuang712/gotato/eval/metrics"
	"github.com/jinhuang712/gotato/eval/trace"
)

// curve is a value of a trial at each of its requests, as one chart of a task
// draws it.
type curve struct {
	title  string
	format func(float64) string
	// top is the value at the top of the y axis, or 0 to take it from the
	// trials.
	top float64
	// optional leaves out a chart in which no trial has a value, for what only
	// some agents tell.
	optional bool
	// of is a trial's values, nil where the trace has none.
	of func(trace.Trace) []*float64
}

// curves are the charts of a task, in order.
var curves = []curve{
	{title: "Prompt tokens", format: thousands, of: func(t trace.Trace) []*float64 { return promptTokens(t.Requests) }},
	{title: "Share of the prompt read from the cache", format: percent, top: 1, of: func(t trace.Trace) []*float64 { return metrics.CacheShare(t.Requests) }},
	{title: "Dollars so far", format: dollars, of: dollarsSoFar},
	{title: "Prompt tokens no compaction shortens: the instruction and the tools", format: thousands, optional: true, of: groupTokens(trace.GroupFixed)},
	{title: "Prompt tokens in Segments, which a merge shortens", format: thousands, optional: true, of: groupTokens(trace.GroupMergeable)},
	{title: "Prompt tokens a compaction closes: what came since the last one", format: thousands, optional: true, of: groupTokens(trace.GroupClosable)},
}

// promptTokens is each request's prompt tokens.
func promptTokens(requests []trace.Request) []*float64 {
	out := make([]*float64, len(requests))
	for i, r := range requests {
		if r.Usage != nil {
			out[i] = new(float64(r.InputTokens))
		}
	}
	return out
}

// dollarsSoFar is what the trial had spent with each request, or no value when
// its cost is not known.
func dollarsSoFar(t trace.Trace) []*float64 {
	out := make([]*float64, len(t.Requests))
	for i, spent := range metrics.Spend(t) {
		out[i] = new(spent)
	}
	return out
}

// groupTokens is the curve of the prompt tokens in the parts of group.
func groupTokens(group trace.Group) func(trace.Trace) []*float64 {
	return func(t trace.Trace) []*float64 { return metrics.GroupTokens(t.Requests, group) }
}
