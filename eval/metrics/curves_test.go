package metrics

import (
	"math"
	"testing"

	"github.com/jinhuang712/gotato/eval/trace"
	"github.com/jinhuang712/gotato/models/catalog"
)

// step is a request with its input, output, cache-read and cache-write
// tokens, and the bytes of Tool Results that entered before it.
func step(input, output, read, write uint64, results int) trace.Request {
	return trace.Request{
		InputTokens: new(input), OutputTokens: new(output),
		CacheReadTokens: new(read), CacheWriteTokens: new(write), ToolResultBytes: &results,
	}
}

// near reports whether *got is want, within rounding.
func near(got *float64, want float64) bool {
	return got != nil && math.Abs(*got-want) < 1e-9
}

// Growth is the last request's input less the first's over the steps
// between; one request, or a first or last with no input, gives none.
func TestContextGrowth(t *testing.T) {
	three := []trace.Request{step(1000, 50, 0, 1000, 0), step(1500, 50, 1000, 500, 300), step(2200, 50, 1500, 700, 0)}
	if g := ContextGrowth(three); !near(g, 600) {
		t.Errorf("growth = %v, want 600", g)
	}
	if g := ContextGrowth(three[:1]); g != nil {
		t.Errorf("growth of one request = %v, want none", *g)
	}
	blind := []trace.Request{three[0], {OutputTokens: new(uint64(1))}}
	if g := ContextGrowth(blind); g != nil {
		t.Errorf("growth with no last input = %v, want none", *g)
	}
}

// A request that read less than the one before held in the cache is a
// break, unless a compaction came between them; one request, or tokens not
// reported, give none.
func TestCacheBreaks(t *testing.T) {
	requests := []trace.Request{
		step(1000, 10, 0, 1000, 0),
		step(1200, 10, 1000, 200, 0), // read all the first held
		step(1400, 10, 0, 1400, 0),   // a break: read 0 of 1,200
		step(600, 10, 0, 600, 0),     // after a compaction: not a break
	}
	marks := []trace.Mark{{Kind: trace.MarkLargeResult, Before: 2}, {Kind: trace.MarkCompaction, Before: 3}}
	if n := CacheBreaks(trace.Trace{Requests: requests, Marks: marks}); n == nil || *n != 1 {
		t.Errorf("breaks = %v, want 1", n)
	}
	if n := CacheBreaks(trace.Trace{Requests: requests, Marks: marks[:1]}); n == nil || *n != 2 {
		t.Errorf("breaks with no compaction = %v, want 2", n)
	}
	if n := CacheBreaks(trace.Trace{Requests: requests[:1]}); n != nil {
		t.Errorf("breaks of one request = %d, want none", *n)
	}
	blind := []trace.Request{{InputTokens: new(uint64(5))}, {InputTokens: new(uint64(9))}}
	if n := CacheBreaks(trace.Trace{Requests: blind}); n != nil {
		t.Errorf("breaks with no cache tokens = %d, want none", *n)
	}
}

// At the steps Tool Results entered, their part of the growth is the growth
// less the reply before's output; a compaction's step and a step that did
// not grow count for neither side; absent tokens or no growth give none.
func TestToolResultShare(t *testing.T) {
	requests := []trace.Request{
		step(1000, 100, 0, 0, 0),
		step(1900, 50, 0, 0, 4000), // grew 900, of which 800 Tool Results
		step(2000, 50, 0, 0, 0),    // grew 100: the reply and a prompt
		step(800, 50, 0, 0, 0),     // after a compaction
		step(1100, 50, 0, 0, 100),  // grew 300, of which 250 Tool Results
	}
	tr := trace.Trace{Requests: requests, Marks: []trace.Mark{{Kind: trace.MarkCompaction, Before: 3}}}
	if s := ToolResultShare(tr); !near(s, 1050.0/1300) {
		t.Errorf("share = %v, want 1050/1300", s)
	}
	if s := ToolResultShare(trace.Trace{Requests: requests[:1]}); s != nil {
		t.Errorf("share of one request = %v, want none", *s)
	}
	blind := []trace.Request{requests[0], {InputTokens: new(uint64(1500)), OutputTokens: new(uint64(1))}}
	if s := ToolResultShare(trace.Trace{Requests: blind}); s != nil {
		t.Errorf("share with no Tool Result sizes = %v, want none", *s)
	}
}

// Spend climbs by each request's cost to the trial's cost, and is absent
// with the cost; the cache share is per request, absent where a request
// does not report its tokens.
func TestSpendAndCacheShare(t *testing.T) {
	tr := trace.Trace{
		Requests: []trace.Request{step(1000, 100, 0, 1000, 0), step(2000, 100, 1000, 1000, 0), {}},
		Env:      trace.Env{Rates: &catalog.Rates{Input: 1, CacheRead: 0.1, CacheWrite: 1.25, Output: 5}},
	}
	if s := Spend(tr); s != nil {
		t.Errorf("spend with a request that reports nothing = %v, want none", s)
	}
	tr.Requests = tr.Requests[:2]
	s := Spend(tr)
	first := (1000*1.25 + 100*5) / 1e6
	second := first + (1000*0.1+1000*1.25+100*5)/1e6
	if len(s) != 2 || !near(&s[0], first) || !near(&s[1], second) || !near(Cost(tr), second) {
		t.Errorf("spend = %v, want %v then %v", s, first, second)
	}
	shares := CacheShare(append(tr.Requests, trace.Request{}))
	if shares[0] == nil || *shares[0] != 0 || !near(shares[1], 0.5) || shares[2] != nil {
		t.Errorf("cache shares = %v", shares)
	}
}

// A trial's cost holds the requests that wrote its Recaps, the spend takes
// each with the request its compaction came before, or with the last, and
// the compactions are counted apart from the merges.
func TestTheRecapsAreSpentAndTheCompactionsCounted(t *testing.T) {
	recap := step(1000, 100, 1000, 0, 0)
	tr := trace.Trace{
		Requests: []trace.Request{step(1000, 100, 0, 1000, 0), step(2000, 100, 1000, 1000, 0)},
		Marks: []trace.Mark{
			{Kind: trace.MarkLargeResult, Before: 0},
			{Kind: trace.MarkCompaction, Before: 1, Recap: &recap},
			{Kind: trace.MarkCompaction, Before: 2, Merged: 2, Recap: &recap},
			{Kind: trace.MarkCompaction, Before: 2},
		},
		Env: trace.Env{Rates: &catalog.Rates{Input: 1, CacheRead: 0.1, CacheWrite: 1.25, Output: 5}},
	}
	one := (1000*0.1 + 100*5) / 1e6
	first := (1000*1.25 + 100*5) / 1e6
	second := first + (1000*0.1+1000*1.25+100*5)/1e6 + 2*one
	if got := RecapCost(tr); !near(got, 2*one) {
		t.Errorf("the Recaps cost %v, want %v", got, 2*one)
	}
	if s := Spend(tr); len(s) != 2 || !near(&s[0], first) || !near(&s[1], second) || !near(Cost(tr), second) {
		t.Errorf("spend = %v and cost = %v, want %v then %v", s, Cost(tr), first, second)
	}
	if closed, merges := Compactions(tr.Marks); closed != 2 || merges != 1 {
		t.Errorf("%d compactions and %d merges, want 2 and 1", closed, merges)
	}
	res := Of(tr, Verdict{Pass: true}, nil)
	if res.Compactions != 2 || res.Merges != 1 || !near(res.RecapCostUSD, 2*one) {
		t.Errorf("the readings = %d compactions, %d merges, Recaps %v", res.Compactions, res.Merges, res.RecapCostUSD)
	}
	tr.Marks = tr.Marks[:1]
	if res := Of(tr, Verdict{Pass: true}, nil); res.RecapCostUSD != nil || res.Compactions != 0 {
		t.Errorf("a trial that did not compact reads %+v", res)
	}
	if RecapCost(trace.Trace{Marks: tr.Marks}) != nil {
		t.Error("a Recap cost with no rates")
	}
}
