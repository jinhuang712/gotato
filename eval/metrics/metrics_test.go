package metrics

import (
	"math"
	"testing"

	"github.com/jinhuang712/gotato/eval/trace"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/models/catalog"
)

// call is a call of tool that ended with status, executed or not.
func call(tool string, status trace.CallStatus, executed bool, args string) trace.Call {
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
	if n := rereads(calls); n != 1 {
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
	if n := wastedCalls(calls); n != 1 {
		t.Errorf("wasted = %d, want 1", n)
	}
	errs, recovered := toolErrors(calls)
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
	if errs, recovered := toolErrors(calls); errs != 2 || recovered != 1 {
		t.Errorf("errors = %d, recovered = %d, want 2 errors and 1 recovery", errs, recovered)
	}
}

// A call no tool could be read from has recovered once the tool it names ran.
func TestToolErrorsFollowsACallThatWasNotRead(t *testing.T) {
	calls := []trace.Call{
		{Tool: "call", Request: 1, Status: trace.StatusFailed, Arguments: `{"name":"files.read","parameters":["a"]}`},
		{Tool: "call", Request: 1, Status: trace.StatusFailed, Arguments: `{"name":"files.write","parameters":["a"]}`},
		{Tool: "call", Request: 1, Status: trace.StatusFailed},
		{Tool: "files.read", Request: 2, Status: trace.StatusOK, Arguments: `{"path":"a"}`},
	}
	if errs, recovered := toolErrors(calls); errs != 3 || recovered != 1 {
		t.Errorf("errors = %d, recovered = %d, want 3 errors and 1 recovery", errs, recovered)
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
	if errs, recovered := toolErrors(calls); errs != 3 || recovered != 1 {
		t.Errorf("errors = %d, recovered = %d, want 3 errors and 1 recovery", errs, recovered)
	}
}

// A Run that ended as completed with a failing check is a false completion;
// a failed Run or a passing check is not.
func TestFalseCompletion(t *testing.T) {
	done := trace.Trace{Final: trace.Final{Status: trace.StatusCompleted}}
	failed := trace.Trace{Final: trace.Final{Status: "failed"}}
	if !falseCompletion(done, false) || falseCompletion(done, true) || falseCompletion(failed, false) {
		t.Error("false completion is not a completed Run with a failing check")
	}
}

// A request whose prompt is past a tier's size is priced at that tier;
// a request that does not report its tokens is counted apart; with no rates, or
// no request that reports its tokens, the cost is absent rather than 0.
func TestCostTakesTiersAndIsAbsentWithoutData(t *testing.T) {
	rates := &catalog.Rates{Input: 1, Output: 2, Tiers: []catalog.RateTier{{AboveTokens: 1000, Input: 10, Output: 20}}}
	small := trace.Request{Usage: &models.Usage{InputTokens: 1000, OutputTokens: 10}}
	large := trace.Request{Usage: &models.Usage{InputTokens: 1001, OutputTokens: 10}}
	tr := trace.Trace{Requests: []trace.Request{small, large}, Env: trace.Env{Rates: rates}}
	want := (1000*1 + 10*2 + 1001*10 + 10*20) / 1e6
	if got := cost(tr); got == nil || math.Abs(*got-want) > 1e-12 {
		t.Errorf("cost = %v, want %v", got, want)
	}
	if cost(trace.Trace{Requests: tr.Requests}) != nil {
		t.Error("a cost with no rates")
	}
	tr.Requests = append(tr.Requests, trace.Request{})
	if got := cost(tr); got == nil || math.Abs(*got-want) > 1e-12 || unpricedRequests(tr) != 1 {
		t.Errorf("cost with a request that reports no tokens = %v and %d of unknown cost, want %v and 1", got, unpricedRequests(tr), want)
	}
	if cost(trace.Trace{Requests: tr.Requests[2:], Env: tr.Env}) != nil {
		t.Error("a cost with no request that reports its tokens")
	}
	if cacheHitRate([]trace.Request{{}}) != nil {
		t.Error("a cache hit rate with no tokens reported")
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
		if got := score(output); got == nil || math.Abs(*got-want) > 1e-12 {
			t.Errorf("Score(%q) = %v, want %v", output, got, want)
		}
	}
	for _, output := range []string{"", "12 of 15 right", "the score: 3/4", "score: 4/3", "score: 0/0", "score: a/b"} {
		if got := score(output); got != nil {
			t.Errorf("Score(%q) = %v, want none", output, *got)
		}
	}
}

func TestCompactionSecondsSumsNonCanceledCompactions(t *testing.T) {
	if got := compactionSeconds(nil); got != nil {
		t.Fatalf("CompactionSeconds(nil) = %v, want nil", *got)
	}
	marks := []trace.Mark{
		{Kind: trace.MarkCompaction, DurationMS: new(12500.0)},
		{Kind: trace.MarkCompactionFailed, Cause: "canceled", DurationMS: new(500.0)},
		{Kind: trace.MarkCompactionFailed, Cause: "model_failure", DurationMS: new(1500.0)},
	}
	got := compactionSeconds(marks)
	if got == nil || math.Abs(*got-14.0) > 1e-9 {
		t.Fatalf("CompactionSeconds = %v, want 14.0", got)
	}
}

func TestSteadyCacheHitRateExcludesColdFirstRequest(t *testing.T) {
	r1 := trace.Request{Usage: &models.Usage{InputTokens: 5000, CacheReadTokens: 0}}
	r2 := trace.Request{Usage: &models.Usage{InputTokens: 5200, CacheReadTokens: 5000}}
	r3 := trace.Request{Usage: &models.Usage{InputTokens: 5400, CacheReadTokens: 5200}}
	if steadyCacheHitRate(nil) != nil || steadyCacheHitRate([]trace.Request{r1}) != nil {
		t.Fatal("SteadyCacheHitRate must be nil for fewer than 2 requests")
	}
	got := steadyCacheHitRate([]trace.Request{r1, r2, r3})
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
		if _, n := toolErrors(calls); n != 0 {
			t.Errorf("different targets at %v: got %d recoveries", indices, n)
		}
		calls[1].Arguments = calls[0].Arguments
		if _, n := toolErrors(calls); n != 1 {
			t.Errorf("matching targets at %v: got %d recoveries", indices, n)
		}
	}
}
