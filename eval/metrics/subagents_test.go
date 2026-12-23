package metrics

import (
	"math"
	"testing"

	"github.com/jinhuang712/gotato/eval/trace"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/models/catalog"
)

func TestSubagentMetricsAndCostPricing(t *testing.T) {
	rates := &catalog.Rates{
		Input: 1, CacheRead: 0.1, CacheWrite: 1.25, Output: 5,
		Tiers: []catalog.RateTier{{AboveTokens: 10000, Input: 10, CacheRead: 1, CacheWrite: 12.5, Output: 50}},
	}
	tr := trace.Trace{
		Requests: []trace.Request{
			{Usage: &models.Usage{InputTokens: 4000, OutputTokens: 100}},
			{Usage: &models.Usage{InputTokens: 6500, OutputTokens: 200, CacheReadTokens: 4000}},
		},
		Calls: []trace.Call{
			{
				Tool: "spawn", Status: trace.StatusOK, Executed: new(true),
				// Total input across 3 turns is 12,000 (> 10,000 tier), but peak per-request is 5,000, so base tier applies.
				Subagent: &trace.SubagentUsage{
					SessionID: "c1", Mode: "wait", SpawnLatencyMS: new(30.0),
					Turns: 3, PeakInputTokens: 5000,
					InputTokens: 12000, OutputTokens: 300, CacheReadTokens: 8000, CacheWriteTokens: 1000,
				},
			},
			{
				Tool: "spawn", Status: trace.StatusOK, Executed: new(true),
				Subagent: &trace.SubagentUsage{
					SessionID: "c2", Mode: "wait", SpawnLatencyMS: new(50.0),
					Turns: 1, PeakInputTokens: 2000,
					InputTokens: 2000, OutputTokens: 100,
				},
			},
			// Refused spawn does not count toward executed subagents.
			{Tool: "spawn", Status: trace.StatusFailed, Executed: new(false)},
		},
		Env: trace.Env{Rates: rates},
	}

	got := Of(tr, Verdict{Pass: true}, nil)
	if got.PeakContextTokens == nil || *got.PeakContextTokens != 6500 {
		t.Fatalf("PeakContextTokens = %v, want 6500", got.PeakContextTokens)
	}
	if got.Subagents != 2 || got.SubagentTurns != 4 {
		t.Fatalf("Subagents=%d SubagentTurns=%d, want 2 and 4", got.Subagents, got.SubagentTurns)
	}
	if got.SpawnLatencyMS == nil || math.Abs(*got.SpawnLatencyMS-40.0) > 1e-9 {
		t.Fatalf("SpawnLatencyMS = %v, want 40.0", got.SpawnLatencyMS)
	}
	// c1: 3000*1 + 8000*0.1 + 1000*1.25 + 300*5 = 6550 / 1e6; c2: 2000*1 + 100*5 = 2500 / 1e6.
	wantSub := (6550.0 + 2500.0) / 1e6
	if got.SubagentCostUSD == nil || math.Abs(*got.SubagentCostUSD-wantSub) > 1e-12 {
		t.Fatalf("SubagentCostUSD = %v, want %v", got.SubagentCostUSD, wantSub)
	}
	// Parent: req1 (4000*1 + 100*5 = 4500) + req2 (2500*1 + 4000*0.1 + 200*5 = 3900) = 8400 / 1e6.
	wantTotal := 8400.0/1e6 + wantSub
	if got.CostUSD == nil || math.Abs(*got.CostUSD-wantTotal) > 1e-12 {
		t.Fatalf("CostUSD = %v, want %v", got.CostUSD, wantTotal)
	}
	// A sub-agent on another model costs what that model does: 2000*2 + 100*10 = 5000 / 1e6.
	tr.Calls[1].Subagent.Rates = &catalog.Rates{Input: 2, Output: 10}
	if own := subagentCost(tr); own == nil || math.Abs(*own-(6550.0+5000.0)/1e6) > 1e-12 {
		t.Fatalf("SubagentCost with a model of its own = %v, want %v", own, (6550.0+5000.0)/1e6)
	}
	if empty := Of(trace.Trace{Env: trace.Env{Rates: rates}}, Verdict{Pass: true}, nil); empty.PeakContextTokens != nil || empty.SubagentCostUSD != nil || empty.SpawnLatencyMS != nil {
		t.Fatalf("absent subagent/context readings populated on empty trace: %+v", empty)
	}
}

// Only what the main session reads after the first answer counts: not what it
// read before or asked for beside the spawn, not the answers, not a spawn that
// was refused, and not one that went on in the background.
func TestBytesAfterSpawn(t *testing.T) {
	read := func(n int) trace.Call { return trace.Call{Tool: "read", Status: trace.StatusOK, ResultBytes: &n} }
	refused := trace.Call{Tool: "spawn", Status: trace.StatusFailed, Executed: new(false)}
	answered := trace.Call{Tool: "spawn", Status: trace.StatusOK, ResultBytes: new(900), Subagent: &trace.SubagentUsage{Mode: "wait"}}
	background := trace.Call{Tool: "spawn", Status: trace.StatusOK, ResultBytes: new(90), Subagent: &trace.SubagentUsage{Mode: "notify"}}
	in := func(request int, c trace.Call) trace.Call { c.Request = request; return c }
	for _, tc := range []struct {
		name  string
		calls []trace.Call
		want  *int
	}{
		{"never delegated", []trace.Call{read(10), refused, read(20)}, nil},
		{"read nothing again", []trace.Call{read(10), answered, answered}, new(0)},
		{"read again", []trace.Call{read(10), answered, read(20), answered, read(30)}, new(50)},
		{"read while one works in the background", []trace.Call{background, read(20)}, nil},
		{"read beside the spawn, in one reply", []trace.Call{in(1, answered), in(1, read(20)), in(2, read(30))}, new(30)},
	} {
		got := bytesAfterSpawn(tc.calls)
		if (got == nil) != (tc.want == nil) || got != nil && *got != *tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

// What a sub-agent cost is known from its use and its own prices alone. One
// that reports no use, or ran on another model with no prices, is counted
// apart and priced at no other's rates.
func TestASubagentOfUnknownCostIsCountedApart(t *testing.T) {
	spawn := func(u trace.SubagentUsage) trace.Call {
		return trace.Call{Tool: "spawn", Status: trace.StatusOK, Executed: new(true), Subagent: &u}
	}
	own, million := &catalog.Rates{Input: 2}, models.Usage{InputTokens: 1e6}
	for _, tc := range []struct {
		name     string
		child    trace.SubagentUsage
		cost     *float64
		unpriced int
	}{
		{"on the trial's model", trace.SubagentUsage{Mode: "wait", Model: "p/m", Turns: 1, Usage: million}, new(1.0), 0},
		{"of an older record that names no model", trace.SubagentUsage{Turns: 1, Usage: million}, new(1.0), 0},
		{"on another model with prices", trace.SubagentUsage{Mode: "wait", Model: "p/big", Rates: own, Turns: 1, Usage: million}, new(2.0), 0},
		{"on another model with none", trace.SubagentUsage{Mode: "wait", Model: "own/big", Turns: 1, Usage: million}, nil, 1},
		{"in the background", trace.SubagentUsage{Mode: "notify", SessionID: "c1"}, nil, 1},
		{"detached", trace.SubagentUsage{Mode: "detach", SessionID: "c1"}, nil, 1},
		{"that never started a request", trace.SubagentUsage{Mode: "wait", SessionID: "c1"}, nil, 0},
	} {
		got := Of(trace.Trace{
			Calls: []trace.Call{spawn(tc.child)},
			Env:   trace.Env{Model: "p/m", Rates: &catalog.Rates{Input: 1}},
		}, Verdict{Pass: true}, nil)
		if (got.SubagentCostUSD == nil) != (tc.cost == nil) || tc.cost != nil && *got.SubagentCostUSD != *tc.cost {
			t.Errorf("a sub-agent %s cost %v, want %v", tc.name, got.SubagentCostUSD, tc.cost)
		}
		if got.UnpricedSubagents != tc.unpriced {
			t.Errorf("a sub-agent %s: %d of unknown cost, want %d", tc.name, got.UnpricedSubagents, tc.unpriced)
		}
	}
}
