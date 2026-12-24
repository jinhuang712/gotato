// Package metrics computes the readings of a trial as pure functions of its
// trace, its check result and its task's counts. It calls no model and reads
// no file. A reading the trace cannot give (an agent that does not report
// tokens, a model with no rates) is absent, never 0.
package metrics

import (
	"cmp"
	"encoding/json"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/jinhuang712/gotato/eval/task"
	"github.com/jinhuang712/gotato/eval/trace"
	"github.com/jinhuang712/gotato/models"
)

// Result is the readings of one trial.
type Result struct {
	// Pass is whether the task's check passed.
	Pass bool `json:"pass"`
	// FalseCompletion is a trial whose Run ended as completed while its check
	// failed: the Agent said it was done and it was not.
	FalseCompletion bool `json:"false_completion"`
	// WallSeconds is the wall time of the agent's process.
	WallSeconds *float64 `json:"wall_seconds,omitempty"`
	// Requests is the count of model requests.
	Requests int `json:"requests"`
	// ToolCalls is the count of tool calls the model made.
	ToolCalls int `json:"tool_calls"`
	// WastedCalls counts the tool calls refused before their tool ran, such
	// as a call whose arguments did not fit the tool.
	WastedCalls int `json:"wasted_calls"`
	// ToolErrors counts the tool calls that did not end as ok, refused ones
	// included.
	ToolErrors int `json:"tool_errors"`
	// RecoveredErrors counts the ToolErrors followed by a successful call
	// of the same tool in a later model reply when requests are known.
	RecoveredErrors int `json:"recovered_errors"`
	// Rereads counts the reads of lines the trial had read before.
	Rereads int `json:"rereads"`
	// CostUSD is the trial's cost in US dollars at the trace's rates, as far as
	// its requests tell.
	CostUSD *float64 `json:"cost_usd,omitempty"`
	// UnpricedRequests counts the requests that named no tokens, such as one
	// whose reply was cut off, so CostUSD is less than what the trial spent.
	UnpricedRequests int `json:"unpriced_requests,omitempty"`
	// CacheHitRate is the share of prompt tokens read from the cache.
	CacheHitRate *float64 `json:"cache_hit_rate,omitempty"`
	// SteadyCacheHitRate is CacheHitRate over the requests past the first,
	// whose cache was cold.
	SteadyCacheHitRate *float64 `json:"steady_cache_hit_rate,omitempty"`
	// ContextGrowth is the prompt tokens added per request.
	ContextGrowth *float64 `json:"context_growth,omitempty"`
	// Score is the share of its answers a check says are right, for a check
	// that counts them.
	Score *float64 `json:"score,omitempty"`
	// Compactions counts the compactions that closed a Segment, Merges those
	// that merged the oldest Segments, and CompactionFailures those that failed,
	// but for the ones a new message canceled.
	Compactions        int `json:"compactions,omitempty"`
	CompactionFailures int `json:"compaction_failures,omitempty"`
	Merges             int `json:"merges,omitempty"`
	// CompactionSeconds is the wall time the compactions took, the failed ones
	// among them, and RecapCostUSD what the requests that wrote their Recaps
	// cost, which CostUSD holds too.
	CompactionSeconds *float64 `json:"compaction_seconds,omitempty"`
	RecapCostUSD      *float64 `json:"recap_cost_usd,omitempty"`
	// CacheBreaks is the count of requests that read less from the cache than
	// the one before held there.
	CacheBreaks *int `json:"cache_breaks,omitempty"`
	// ToolResultShare is the estimated share of the prompt's growth that is
	// Tool Results.
	ToolResultShare *float64 `json:"tool_result_share,omitempty"`
	// PeakContextTokens is the largest prompt of a request of the main Session.
	PeakContextTokens *int `json:"peak_context_tokens,omitempty"`
	// Subagents counts executed spawn calls, SubagentTurns sums the model
	// requests of the sub-agents the main Session waited for, and
	// SubagentCostUSD is the portion of CostUSD they spent.
	Subagents       int      `json:"subagents,omitempty"`
	SubagentTurns   int      `json:"subagent_turns,omitempty"`
	SubagentCostUSD *float64 `json:"subagent_cost_usd,omitempty"`
	// UnpricedSubagents counts the sub-agents whose cost no reading holds, so
	// CostUSD is less than what the trial spent.
	UnpricedSubagents int `json:"unpriced_subagents,omitempty"`
	// SpawnLatencyMS is the median time a spawn took to start its sub-agent.
	SpawnLatencyMS *float64 `json:"spawn_latency_ms,omitempty"`
	// BytesAfterSpawn is what the main Session still read once a sub-agent had
	// answered.
	BytesAfterSpawn *int `json:"bytes_after_spawn,omitempty"`
	// Counts are the task's counts, by name.
	Counts map[string]int `json:"counts,omitempty"`
}

// Verdict is what the check of a task said of a trial.
type Verdict struct {
	Pass bool
	// Output is what the check printed.
	Output string
}

// Of computes every reading of one trial.
func Of(tr trace.Trace, verdict Verdict, counts []task.Count) Result {
	errs, recovered := toolErrors(tr.Calls)
	closed, merges, failed := compactions(tr.Marks)
	spawns, turns := subagents(tr.Calls)
	return Result{
		Compactions:        closed,
		Merges:             merges,
		CompactionFailures: failed,
		CompactionSeconds:  compactionSeconds(tr.Marks),
		RecapCostUSD:       recapCost(tr),
		Pass:               verdict.Pass,
		Score:              score(verdict.Output),
		FalseCompletion:    falseCompletion(tr, verdict.Pass),
		WallSeconds:        tr.Process.WallSeconds,
		Requests:           len(tr.Requests),
		ToolCalls:          len(tr.Calls),
		WastedCalls:        wastedCalls(tr.Calls),
		ToolErrors:         errs,
		RecoveredErrors:    recovered,
		Rereads:            rereads(tr.Calls),
		CostUSD:            cost(tr),
		UnpricedRequests:   unpricedRequests(tr),
		CacheHitRate:       cacheHitRate(tr.Requests),
		SteadyCacheHitRate: steadyCacheHitRate(tr.Requests),
		ContextGrowth:      contextGrowth(tr),
		CacheBreaks:        cacheBreaks(tr),
		ToolResultShare:    toolResultShare(tr),
		PeakContextTokens:  peakContextTokens(tr.Requests),
		Subagents:          spawns,
		SubagentTurns:      turns,
		SubagentCostUSD:    subagentCost(tr),
		UnpricedSubagents:  unpricedSubagents(tr),
		SpawnLatencyMS:     spawnLatencyMS(tr.Calls),
		BytesAfterSpawn:    bytesAfterSpawn(tr.Calls),
		Counts:             countsOf(tr.Calls, counts),
	}
}

// scoreLine is the line a check prints to say how many of its answers are
// right, as "score: 14/15".
var scoreLine = regexp.MustCompile(`(?m)^score:[ \t]*(\d+)[ \t]*/[ \t]*(\d+)[ \t]*$`)

// score is the share of its answers a check says are right, from the last
// line of its output that reads "score: <right>/<of>". A pass says whether a
// trial did its task, and a score how much of it, which tells two trials that
// both failed apart. It is absent for a check that prints no such line, or one
// whose numbers make no share.
func score(checkOutput string) *float64 {
	found := scoreLine.FindAllStringSubmatch(checkOutput, -1)
	if len(found) == 0 {
		return nil
	}
	last := found[len(found)-1]
	right, errRight := strconv.Atoi(last[1])
	of, errOf := strconv.Atoi(last[2])
	if errRight != nil || errOf != nil || of == 0 || right > of {
		return nil
	}
	return new(float64(right) / float64(of))
}

// falseCompletion is true when the Run ended as completed and the check
// failed.
func falseCompletion(tr trace.Trace, pass bool) bool {
	return !pass && tr.Final.Status == trace.StatusCompleted
}

// wastedCalls is the count of calls refused before their tool ran.
func wastedCalls(calls []trace.Call) int {
	n := 0
	for _, c := range calls {
		if c.Refused() {
			n++
		}
	}
	return n
}

// fileArgs are the arguments of read, write and edit that say which part of
// a file a call touched.
type fileArgs struct {
	Path   string `json:"path"`
	Offset int    `json:"offset"`
	Limit  int    `json:"limit"`
}

// rereads is the count of read calls that read the same lines of a file as an
// earlier read of the trial that ended as ok, with no write or edit of the file
// between. A read after a compaction counts too, though the Context no longer
// holds the first.
func rereads(calls []trace.Call) int {
	seen := map[fileArgs]bool{}
	n := 0
	for _, c := range calls {
		a, ok := fileOf(c)
		if !ok {
			continue
		}
		switch c.Tool {
		case "read":
			if seen[a] {
				n++
			}
			seen[a] = true
		case "write", "edit":
			forget(seen, a.Path)
		}
	}
	return n
}

// fileOf returns the file arguments of a call that ended as ok and names a
// path.
func fileOf(c trace.Call) (fileArgs, bool) {
	var a fileArgs
	if c.Status != trace.StatusOK || json.Unmarshal([]byte(c.Arguments), &a) != nil || a.Path == "" {
		return a, false
	}
	a.Path = filepath.Clean(a.Path)
	return a, true
}

// forget drops from seen every read of path.
func forget(seen map[fileArgs]bool, path string) {
	for k := range seen {
		if k.Path == path {
			delete(seen, k)
		}
	}
}

// toolErrors counts failed calls and those followed by a success of the
// same tool in a later model reply. Without request numbers only call order
// is known. A call that no tool could be read from is of the tool it names,
// when it names one.
func toolErrors(calls []trace.Call) (errs, recovered int) {
	type success struct {
		request   int
		unindexed bool
	}
	later := map[toolTarget]success{}
	for _, c := range slices.Backward(calls) {
		target, known := targetOf(c)
		s := later[target]
		switch {
		case c.Status == "":
			continue
		case c.Status != trace.StatusOK:
			errs++
			if s.unindexed || s.request > c.Request {
				recovered++
			}
		case known:
			s.request = max(s.request, c.Request)
			s.unindexed = s.unindexed || c.Request == 0
			later[target] = s
		}
	}
	return errs, recovered
}

// retiredCallTool ran the tools of MCP servers in runs of earlier versions,
// whose traces keep it as the tool of the call.
const retiredCallTool = "call_tool"

type toolTarget struct {
	name, destination string
}

func targetOf(c trace.Call) (toolTarget, bool) {
	key := toolTarget{name: c.Tool}
	if c.Tool != models.CallToolName && c.Tool != retiredCallTool {
		return key, true
	}
	// [CONTRACT] a stripped call has no arguments to name the tool.
	var args struct {
		Name string `json:"name"`
		Tool string `json:"tool"`
	}
	if json.Unmarshal([]byte(c.Arguments), &args) != nil {
		return key, false
	}
	if c.Tool == models.CallToolName {
		named := strings.TrimSpace(args.Name)
		return toolTarget{name: cmp.Or(named, c.Tool)}, named != ""
	}
	key.destination = strings.TrimSpace(args.Tool)
	return key, key.destination != ""
}

// countsOf takes each count of a task: the calls of its tool whose raw
// arguments match its pattern and that ended with its status.
func countsOf(calls []trace.Call, counts []task.Count) map[string]int {
	if len(counts) == 0 {
		return nil
	}
	out := make(map[string]int, len(counts))
	for _, c := range counts {
		out[c.Name] = 0
		for _, call := range calls {
			if c.Matches(call) {
				out[c.Name]++
			}
		}
	}
	return out
}
