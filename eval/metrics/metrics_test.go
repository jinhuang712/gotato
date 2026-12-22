package metrics

import (
	"math"
	"testing"

	"github.com/jinhuang712/gotato/eval/trace"
	"github.com/jinhuang712/gotato/models/catalog"
)

// call is a call of tool that ended with status, executed or not.
func call(tool, status string, executed bool, args string) trace.Call {
	return trace.Call{Tool: tool, Status: status, Executed: &executed, Arguments: args}
}

// A reread is a read of the same lines as an earlier read that ended as ok;
// a read of other lines, a read after a failed one and a read after the file
// was written are not.
func TestRereads(t *testing.T) {
	ok := trace.StatusOK
	calls := []trace.Call{
		call("read", ok, true, `{"path":"a.py"}`),
		call("read", ok, true, `{"path":"./a.py"}`),
		call("read", ok, true, `{"path":"a.py","offset":10,"limit":5}`),
		call("read", trace.StatusFailed, true, `{"path":"b.py"}`),
		call("read", ok, true, `{"path":"b.py"}`),
		call("edit", ok, true, `{"path":"a.py","old_text":"x","new_text":"y"}`),
		call("read", ok, true, `{"path":"a.py"}`),
		call("read", ok, true, `{"path":"a.py","offset":10,"limit":5}`),
	}
	if n := Rereads(calls); n != 1 {
		t.Errorf("rereads = %d, want 1: the second read of a.py whole", n)
	}
}

// A call refused before it ran is wasted and an error; an error is recovered
// when a later call of the same tool ends as ok; a call that never ended is
// neither.
func TestWastedCallsErrorsAndRecovery(t *testing.T) {
	calls := []trace.Call{
		call("edit", trace.StatusFailed, false, `{"edits":"[{"}`),
		call("bash", trace.StatusFailed, true, `{"command":"false"}`),
		call("edit", trace.StatusOK, true, `{"old_text":"a"}`),
		{Tool: "read"},
	}
	if n := WastedCalls(calls); n != 1 {
		t.Errorf("wasted = %d, want 1", n)
	}
	errs, recovered := ToolErrors(calls)
	if errs != 2 || recovered != 1 {
		t.Errorf("errors = %d, recovered = %d, want 2 and 1", errs, recovered)
	}
}

func TestToolErrorsRequiresLaterRequest(t *testing.T) {
	calls := []trace.Call{
		{Tool: "read", Request: 1, Status: trace.StatusFailed},
		{Tool: "read", Request: 1, Status: trace.StatusOK},
		{Tool: "edit", Request: 1, Status: trace.StatusFailed},
		{Tool: "edit", Request: 1, Status: trace.StatusOK},
		{Tool: "edit", Request: 2, Status: trace.StatusOK},
		{Tool: "read", Request: 3},
	}
	if errs, recovered := ToolErrors(calls); errs != 2 || recovered != 1 {
		t.Errorf("errors = %d, recovered = %d, want 2 errors and 1 recovery", errs, recovered)
	}
}

func TestToolErrorsMatchesCallToolDestination(t *testing.T) {
	calls := []trace.Call{
		{Tool: "call_tool", Request: 1, Status: trace.StatusFailed, Arguments: `{"tool":"files.read"}`},
		{Tool: "call_tool", Request: 1, Status: trace.StatusFailed, Arguments: `{"tool":"files.write"}`},
		{Tool: "call_tool", Request: 1, Status: trace.StatusFailed},
		{Tool: "call_tool", Request: 2, Status: trace.StatusOK, Arguments: `{"tool":" files.read ","arguments":{"path":"b"}}`},
		{Tool: "call_tool", Request: 2, Status: trace.StatusOK},
	}
	if errs, recovered := ToolErrors(calls); errs != 3 || recovered != 1 {
		t.Errorf("errors = %d, recovered = %d, want 3 errors and 1 recovery", errs, recovered)
	}
}

// A Run that ended as completed with a failing check is a false completion;
// a failed Run or a passing check is not.
func TestFalseCompletion(t *testing.T) {
	done := trace.Trace{Final: trace.Final{Status: trace.StatusCompleted}}
	failed := trace.Trace{Final: trace.Final{Status: "failed"}}
	if !FalseCompletion(done, false) || FalseCompletion(done, true) || FalseCompletion(failed, false) {
		t.Error("false completion is not a completed Run with a failing check")
	}
}

// A request whose prompt is past a tier's size is priced at that tier;
// with no rates, or a request that does not report its tokens, the cost is
// absent rather than 0.
func TestCostTakesTiersAndIsAbsentWithoutData(t *testing.T) {
	rates := &catalog.Rates{Input: 1, Output: 2, Tiers: []catalog.RateTier{{AboveTokens: 1000, Input: 10, Output: 20}}}
	small := trace.Request{InputTokens: new(uint64(1000)), OutputTokens: new(uint64(10))}
	large := trace.Request{InputTokens: new(uint64(1001)), OutputTokens: new(uint64(10))}
	tr := trace.Trace{Requests: []trace.Request{small, large}, Env: trace.Env{Rates: rates}}
	want := (1000*1 + 10*2 + 1001*10 + 10*20) / 1e6
	if got := Cost(tr); got == nil || math.Abs(*got-want) > 1e-12 {
		t.Errorf("cost = %v, want %v", got, want)
	}
	if Cost(trace.Trace{Requests: tr.Requests}) != nil {
		t.Error("a cost with no rates")
	}
	tr.Requests = append(tr.Requests, trace.Request{})
	if Cost(tr) != nil {
		t.Error("a cost with a request that reports no tokens")
	}
	if CacheHitRate([]trace.Request{{}}) != nil {
		t.Error("a cache hit rate with no tokens reported")
	}
}

// The cost per success is the cost of every trial over the ones that
// passed, and absent when none did.
func TestCostPerSuccess(t *testing.T) {
	one, three := 1.0, 3.0
	results := []Result{{Pass: true, CostUSD: &one}, {Pass: false, CostUSD: &three}}
	if got := CostPerSuccess(results); got == nil || *got != 4 {
		t.Errorf("cost per success = %v, want 4", got)
	}
	if CostPerSuccess(results[1:]) != nil {
		t.Error("a cost per success with no pass")
	}
}

// A check's score is the share its last score line gives, and is absent
// with no such line or with numbers that make no share.
func TestScoreIsTheShareACheckPrints(t *testing.T) {
	for output, want := range map[string]float64{
		"score: 12/15\n":                     0.8,
		"12 of 15 right\nscore: 15 / 15\n":   1,
		"score: 1/4\nlater\nscore:\t3/4":     0.75,
		"score: 0/5\ncase_1: said 'unknown'": 0,
	} {
		if got := Score(output); got == nil || math.Abs(*got-want) > 1e-12 {
			t.Errorf("Score(%q) = %v, want %v", output, got, want)
		}
	}
	for _, output := range []string{"", "12 of 15 right", "the score: 3/4", "score: 4/3", "score: 0/0", "score: a/b"} {
		if got := Score(output); got != nil {
			t.Errorf("Score(%q) = %v, want none", output, *got)
		}
	}
}

func TestCompactionSecondsSumsNonCanceledCompactions(t *testing.T) {
	if got := CompactionSeconds(nil); got != nil {
		t.Fatalf("CompactionSeconds(nil) = %v, want nil", *got)
	}
	marks := []trace.Mark{
		{Kind: trace.MarkCompaction, DurationMS: new(12500.0)},
		{Kind: trace.MarkCompactionFailed, Cause: "canceled", DurationMS: new(500.0)},
		{Kind: trace.MarkCompactionFailed, Cause: "model_failure", DurationMS: new(1500.0)},
	}
	got := CompactionSeconds(marks)
	if got == nil || math.Abs(*got-14.0) > 1e-9 {
		t.Fatalf("CompactionSeconds = %v, want 14.0", got)
	}
}

func TestSteadyCacheHitRateExcludesColdFirstRequest(t *testing.T) {
	r1 := trace.Request{InputTokens: new(uint64(5000)), CacheReadTokens: new(uint64(0))}
	r2 := trace.Request{InputTokens: new(uint64(5200)), CacheReadTokens: new(uint64(5000))}
	r3 := trace.Request{InputTokens: new(uint64(5400)), CacheReadTokens: new(uint64(5200))}
	if SteadyCacheHitRate(nil) != nil || SteadyCacheHitRate([]trace.Request{r1}) != nil {
		t.Fatal("SteadyCacheHitRate must be nil for fewer than 2 requests")
	}
	got := SteadyCacheHitRate([]trace.Request{r1, r2, r3})
	want := float64(10200) / float64(10600)
	if got == nil || math.Abs(*got-want) > 1e-12 {
		t.Fatalf("SteadyCacheHitRate = %v, want %v", got, want)
	}
}

func TestToolErrorsRequiresTheSameDestinationWithLegacyCalls(t *testing.T) {
	for _, indices := range [][2]int{{0, 0}, {0, 2}, {1, 0}} {
		calls := []trace.Call{
			{Tool: "call_tool", Request: indices[0], Status: trace.StatusFailed, Arguments: `{"tool":"files.read"}`},
			{Tool: "call_tool", Request: indices[1], Status: trace.StatusOK, Arguments: `{"tool":"files.write"}`},
		}
		if _, n := ToolErrors(calls); n != 0 {
			t.Errorf("different targets at %v: got %d recoveries", indices, n)
		}
		calls[1].Arguments = calls[0].Arguments
		if _, n := ToolErrors(calls); n != 1 {
			t.Errorf("matching targets at %v: got %d recoveries", indices, n)
		}
	}
}

func TestSubagentMetricsAndCostPricing(t *testing.T) {
	rates := &catalog.Rates{
		Input: 1, CacheRead: 0.1, CacheWrite: 1.25, Output: 5,
		Tiers: []catalog.RateTier{{AboveTokens: 10000, Input: 10, CacheRead: 1, CacheWrite: 12.5, Output: 50}},
	}
	tr := trace.Trace{
		Requests: []trace.Request{
			{InputTokens: new(uint64(4000)), OutputTokens: new(uint64(100))},
			{InputTokens: new(uint64(6500)), OutputTokens: new(uint64(200)), CacheReadTokens: new(uint64(4000))},
		},
		Calls: []trace.Call{
			{
				Tool: "spawn", Status: trace.StatusOK, Executed: new(true),
				// Total input across 3 turns is 12,000 (> 10,000 tier), but peak per-request is 5,000, so base tier applies.
				Subagent: &trace.SubagentUsage{
					SessionID: "c1", Mode: "wait", SpawnLatencyMS: new(30.0),
					Turns: 3, InputTokens: 12000, OutputTokens: 300,
					CacheReadTokens: 8000, CacheWriteTokens: 1000, PeakInputTokens: 5000,
				},
			},
			{
				Tool: "spawn", Status: trace.StatusOK, Executed: new(true),
				Subagent: &trace.SubagentUsage{
					SessionID: "c2", Mode: "wait", SpawnLatencyMS: new(50.0),
					Turns: 1, InputTokens: 2000, OutputTokens: 100, PeakInputTokens: 2000,
				},
			},
			// Refused spawn does not count toward executed subagents.
			{Tool: "spawn", Status: trace.StatusFailed, Executed: new(false)},
		},
		Env: trace.Env{Rates: rates},
	}

	got := Of(tr, true, nil)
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
	if empty := Of(trace.Trace{Env: trace.Env{Rates: rates}}, true, nil); empty.PeakContextTokens != nil || empty.SubagentCostUSD != nil || empty.SpawnLatencyMS != nil {
		t.Fatalf("absent subagent/context readings populated on empty trace: %+v", empty)
	}
}
