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
	// Rereads counts the reads of what the Context already holds; see
	// Rereads.
	Rereads int `json:"rereads"`
	// CostUSD is the trial's cost in US dollars at the trace's rates.
	CostUSD *float64 `json:"cost_usd,omitempty"`
	// CacheHitRate is the share of prompt tokens read from the cache.
	CacheHitRate *float64 `json:"cache_hit_rate,omitempty"`
	// SteadyCacheHitRate is CacheHitRate over requests past the cold first
	// request (requests[1:]), absent when fewer than two requests ran.
	SteadyCacheHitRate *float64 `json:"steady_cache_hit_rate,omitempty"`
	// ContextGrowth is the prompt tokens added per request; see
	// ContextGrowth.
	ContextGrowth *float64 `json:"context_growth,omitempty"`
	// Score is the share of its answers a check says are right, for a check
	// that counts them; see Score.
	Score *float64 `json:"score,omitempty"`
	// Compactions counts the compactions that closed a Segment, Merges those
	// that merged the oldest Segments, and RecapCostUSD is what the requests
	// that wrote their Recaps cost, which CostUSD holds too; see Compactions
	// and RecapCost.
	Compactions int `json:"compactions,omitempty"`
	// CompactionFailures counts the compactions that failed, but for those a
	// new message canceled; see FailedCompactions.
	CompactionFailures int `json:"compaction_failures,omitempty"`
	Merges             int `json:"merges,omitempty"`
	// CompactionSeconds is the total wall seconds spent in compactions (and
	// non-canceled failed compactions) that reported duration; absent when none
	// did.
	CompactionSeconds *float64 `json:"compaction_seconds,omitempty"`
	RecapCostUSD      *float64 `json:"recap_cost_usd,omitempty"`
	// CacheBreaks is the count of requests that read less from the cache
	// than the one before held there; see CacheBreaks.
	CacheBreaks *int `json:"cache_breaks,omitempty"`
	// ToolResultShare is the estimated share of the prompt's growth that is
	// Tool Results; see ToolResultShare.
	ToolResultShare *float64 `json:"tool_result_share,omitempty"`
	// PeakContextTokens is the largest single-request prompt size in the parent
	// session; absent when no request reports input tokens.
	PeakContextTokens *int `json:"peak_context_tokens,omitempty"`
	// Subagents counts executed spawn calls, SubagentTurns sums synchronous child
	// model requests, SubagentCostUSD is the portion of CostUSD spent inside
	// synchronous spawned sessions, and SpawnLatencyMS is the median D2.L4 spawn
	// latency in milliseconds across spawn calls that reported it.
	Subagents       int      `json:"subagents,omitempty"`
	SubagentTurns   int      `json:"subagent_turns,omitempty"`
	SubagentCostUSD *float64 `json:"subagent_cost_usd,omitempty"`
	// UnpricedSubagents counts the sub-agents whose cost no reading holds, so
	// CostUSD is less than what the trial spent; see UnpricedSubagents.
	UnpricedSubagents int      `json:"unpriced_subagents,omitempty"`
	SpawnLatencyMS    *float64 `json:"spawn_latency_ms,omitempty"`
	// BytesAfterSpawn is what the main session still read once a sub-agent had
	// answered; see BytesAfterSpawn.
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
	errs, recovered := ToolErrors(tr.Calls)
	closed, merges := Compactions(tr.Marks)
	subagents, subTurns := Subagents(tr.Calls)
	return Result{
		Compactions:        closed,
		Merges:             merges,
		CompactionFailures: FailedCompactions(tr.Marks),
		CompactionSeconds:  CompactionSeconds(tr.Marks),
		RecapCostUSD:       recapSpent(tr),
		Pass:               verdict.Pass,
		Score:              Score(verdict.Output),
		FalseCompletion:    FalseCompletion(tr, verdict.Pass),
		WallSeconds:        tr.Process.WallSeconds,
		Requests:           len(tr.Requests),
		ToolCalls:          len(tr.Calls),
		WastedCalls:        WastedCalls(tr.Calls),
		ToolErrors:         errs,
		RecoveredErrors:    recovered,
		Rereads:            Rereads(tr.Calls),
		CostUSD:            Cost(tr),
		CacheHitRate:       CacheHitRate(tr.Requests),
		SteadyCacheHitRate: SteadyCacheHitRate(tr.Requests),
		ContextGrowth:      ContextGrowth(tr.Requests),
		CacheBreaks:        CacheBreaks(tr),
		ToolResultShare:    ToolResultShare(tr),
		PeakContextTokens:  PeakContextTokens(tr.Requests),
		Subagents:          subagents,
		SubagentTurns:      subTurns,
		SubagentCostUSD:    SubagentCost(tr),
		UnpricedSubagents:  UnpricedSubagents(tr),
		SpawnLatencyMS:     SpawnLatencyMS(tr.Calls),
		BytesAfterSpawn:    BytesAfterSpawn(tr.Calls),
		Counts:             Counts(tr.Calls, counts),
	}
}

// scoreLine is the line a check prints to say how many of its answers are
// right, as "score: 14/15".
var scoreLine = regexp.MustCompile(`(?m)^score:[ \t]*(\d+)[ \t]*/[ \t]*(\d+)[ \t]*$`)

// Score is the share of its answers a check says are right, from the last
// line of its output that reads "score: <right>/<of>". A pass says whether a
// trial did its task, and a score how much of it, which tells two trials that
// both failed apart. It is absent for a check that prints no such line, or one
// whose numbers make no share.
func Score(checkOutput string) *float64 {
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
	share := float64(right) / float64(of)
	return &share
}

// recapSpent is RecapCost for a trial that compacted or tried to, and absent
// for one that did not, which spent nothing on it.
func recapSpent(tr trace.Trace) *float64 {
	if !slices.ContainsFunc(tr.Marks, func(m trace.Mark) bool {
		return m.Kind == trace.MarkCompaction || m.Kind == trace.MarkCompactionFailed
	}) {
		return nil
	}
	return RecapCost(tr)
}

// FalseCompletion is true when the Run ended as completed and the check
// failed.
func FalseCompletion(tr trace.Trace, pass bool) bool {
	return !pass && tr.Final.Status == trace.StatusCompleted
}

// WastedCalls is the count of calls refused before their tool ran.
func WastedCalls(calls []trace.Call) int {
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

// Rereads is the count of read calls that read the same lines of a file as an
// earlier read that ended as ok, with no write or edit of the file between:
// a second copy of what the Context already holds.
func Rereads(calls []trace.Call) int {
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

// ToolErrors counts failed calls and those followed by a success of the
// same tool in a later model reply. Without request numbers only call order
// is known. A call that no tool could be read from is of the tool it names,
// when it names one.
func ToolErrors(calls []trace.Call) (errs, recovered int) {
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

// CacheHitRate is the cache-read tokens over the input tokens, summed over
// the requests that report both. It is absent when none does, or when they
// hold no input.
func CacheHitRate(requests []trace.Request) *float64 {
	var read, input uint64
	for _, r := range requests {
		if r.InputTokens == nil || r.CacheReadTokens == nil {
			continue
		}
		read += *r.CacheReadTokens
		input += *r.InputTokens
	}
	if input == 0 {
		return nil
	}
	rate := float64(read) / float64(input)
	return &rate
}

// SteadyCacheHitRate is the cache-read share across requests after the cold
// first request (requests[1:]). It is absent when fewer than two requests ran
// or none after the first reports input and cache-read tokens.
func SteadyCacheHitRate(requests []trace.Request) *float64 {
	if len(requests) < 2 {
		return nil
	}
	return CacheHitRate(requests[1:])
}

// Counts takes each count of a task: the calls of its tool whose raw
// arguments match its pattern and whose status is its status, where the
// status "refused" is a call refused before its tool ran.
func Counts(calls []trace.Call, counts []task.Count) map[string]int {
	if len(counts) == 0 {
		return nil
	}
	out := make(map[string]int, len(counts))
	for _, c := range counts {
		out[c.Name] = 0
		for _, call := range calls {
			if matches(c, call) {
				out[c.Name]++
			}
		}
	}
	return out
}

// statusRefused is the status a count names for a call refused before it ran.
const statusRefused = "refused"

// matches reports whether call is one that count counts.
func matches(count task.Count, call trace.Call) bool {
	if count.Tool != "" && count.Tool != call.Tool {
		return false
	}
	if re := count.ArgsPattern(); re != nil && !re.MatchString(call.Arguments) {
		return false
	}
	switch count.Status {
	case "":
		return true
	case statusRefused:
		return call.Refused()
	}
	return count.Status == call.Status
}
