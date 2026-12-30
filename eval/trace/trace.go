// Package trace holds the one form every agent's output is turned into, so
// that each metric is written once for every agent. A trace has the model
// requests of a trial, its tool calls, the marks between requests, how it
// ended, what the process used, and the setting it ran in. A value an agent
// does not report is absent (a nil pointer, omitted from JSON), never 0.
package trace

import (
	"slices"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/models/catalog"
)

// Trace is what one trial did.
type Trace struct {
	Requests []Request `json:"requests"`
	Calls    []Call    `json:"calls"`
	// Marks are what happened between requests, in order.
	Marks   []Mark  `json:"marks,omitempty"`
	Final   Final   `json:"final"`
	Process Process `json:"process"`
	Env     Env     `json:"env"`
}

// MarkKind is what a Mark marks.
type MarkKind string

// The kinds of a Mark.
const (
	// MarkCompaction is a compaction of the Context: one that closed a
	// Segment, or one that merged the oldest.
	MarkCompaction MarkKind = "compaction"
	// MarkLargeResult is a Tool Result over one page, kept whole apart
	// from the Context, which holds its preview.
	MarkLargeResult MarkKind = "large_result"
	// MarkCompactionFailed is a compaction that failed, which left the
	// Context as it was.
	MarkCompactionFailed MarkKind = "compaction_failed"
)

// Mark is something that happened between two requests and bears on the
// next one's prompt.
type Mark struct {
	Kind MarkKind `json:"kind"`
	// Before is the index in Requests of the request it came before; it is
	// len(Requests) when no request came after it.
	Before int `json:"before"`
	// Tool and Bytes are, for a large result, the tool and the size of its
	// whole text.
	Tool  string `json:"tool,omitempty"`
	Bytes int    `json:"bytes,omitempty"`
	// Why is the trigger of a compaction attempt. The token counts are the
	// runtime's estimates of message size, not provider usage. A Recap can
	// fail even when the Segment closes successfully.
	Why          string `json:"why,omitempty"`
	TokensBefore int    `json:"tokens_before,omitempty"`
	TokensAfter  int    `json:"tokens_after,omitempty"`
	RecapError   string `json:"recap_error,omitempty"`
	// SuggestedBudgetTokens records an accepted history target in provider
	// tokens. It excludes the tail, which the message estimates include.
	SuggestedBudgetTokens int `json:"suggested_budget_tokens,omitempty"`
	// Merged is, for a compaction that merged Segments, the count of
	// Segments it replaced with one; 0 for one that closed a Segment.
	Merged int `json:"merged,omitempty"`
	// Recap is, for a compaction, the model request that wrote its Recap,
	// where one did.
	Recap *Request `json:"recap,omitempty"`
	// DurationMS is, for a compaction or failed compaction, its total wall
	// duration in milliseconds. RecapDurationMS is the portion spent in the
	// Recap call, in milliseconds.
	DurationMS      *float64 `json:"duration_ms,omitempty"`
	RecapDurationMS *float64 `json:"recap_duration_ms,omitempty"`
	// Cause and Error are, for a compaction that failed, its error code and
	// what the agent said of it, such as what a provider answered.
	Cause string `json:"cause,omitempty"`
	Error string `json:"error,omitempty"`
}

// FailedCompaction reports whether the mark is a compaction that failed, but
// for one that was canceled, which a new message does by design.
func (m Mark) FailedCompaction() bool {
	return m.Kind == MarkCompactionFailed && m.Cause != string(models.CodeCanceled)
}

// Request is one model request: its tokens, and its timing where the agent
// reports them.
type Request struct {
	// Usage is the request's tokens, nil when the agent does not report them,
	// or has none to report, as of a reply that was cut off.
	*models.Usage

	// EmptyReply marks a reply that ended with no visible text or tool calls.
	EmptyReply bool `json:"empty_reply,omitempty"`
	// Turn is the agent's number of the Turn the request belongs to, when it
	// numbers them.
	Turn int `json:"turn,omitempty"`
	// Prompt is the number, from 1, of the task's prompt the request
	// answers, when the agent tells its Runs apart.
	Prompt int `json:"prompt,omitempty"`
	// ToolResultBytes is the size of the Tool Results that entered the
	// conversation since the request before, as the model reads them.
	ToolResultBytes *int `json:"tool_result_bytes,omitempty"`
	// FirstTokenMS is the time from the request to its first streamed text,
	// reasoning or tool call. One the provider refused and took later is timed
	// from when it was sent last.
	FirstTokenMS *float64 `json:"first_token_ms,omitempty"`
	// DurationMS is the time from the request to the end of its reply.
	DurationMS *float64 `json:"duration_ms,omitempty"`
	// Parts is the request part by part, as the agent estimates them before
	// it sends it; absent when the agent tells none.
	Parts []Part `json:"parts,omitempty"`
}

// Group is what a compaction can do to a Part.
type Group string

// The groups of a Part.
const (
	GroupFixed     Group = "fixed"
	GroupMergeable Group = "mergeable"
	GroupClosable  Group = "closable"
)

// Part is one part of a request: its group, what it holds, the name that
// tells it apart, and its estimate in tokens, which is the agent's own and
// not the provider's count.
type Part struct {
	Group  Group  `json:"group"`
	Kind   string `json:"kind"`
	Name   string `json:"name,omitempty"`
	Tokens int    `json:"tokens"`
}

// CallStatus is how a Call ended.
type CallStatus string

// The statuses of a Call, as the runtime names a Tool Result's status, and
// StatusRefused, which no Call states: a task's count asks by it for the calls
// turned away before their tool ran.
const (
	StatusOK       CallStatus = "ok"
	StatusFailed   CallStatus = "failed"
	StatusBlocked  CallStatus = "blocked"
	StatusCanceled CallStatus = "canceled"
	StatusRefused  CallStatus = "refused"
)

// Known reports whether s is one of the statuses.
func (s CallStatus) Known() bool {
	return slices.Contains([]CallStatus{StatusOK, StatusFailed, StatusBlocked, StatusCanceled, StatusRefused}, s)
}

// Call is one tool call the model made.
type Call struct {
	ID   string `json:"id,omitempty"`
	Tool string `json:"tool"`
	Turn int    `json:"turn,omitempty"`
	// Request is the 1-based position in Trace.Requests of the request
	// whose reply made the call, or zero when unknown.
	Request int `json:"request,omitempty"`
	// Arguments is the raw JSON text the model sent.
	Arguments     string `json:"arguments"`
	ArgumentBytes int    `json:"argument_bytes"`
	// Status is the committed outcome, or the execution status when no
	// result was committed. ExecutionStatus records a different outcome
	// at tool end, for example when the result could not be kept.
	ExecutionStatus CallStatus `json:"execution_status,omitempty"`
	Status          CallStatus `json:"status,omitempty"`
	// Code says why a call failed, such as tool_argument_failure.
	Code string `json:"code,omitempty"`
	// Executed is whether the tool ran; false is a call refused before it
	// ran.
	Executed *bool `json:"executed,omitempty"`
	// ResultBytes is the size of the result text the model read back.
	ResultBytes *int     `json:"result_bytes,omitempty"`
	ElapsedMS   *float64 `json:"elapsed_ms,omitempty"`
	// Subagent holds spawn telemetry reported in ToolResult.Metadata, absent for
	// non-spawn calls or traces recorded without sub-agent telemetry.
	Subagent *SubagentUsage `json:"subagent,omitempty"`
}

// ToolSpawn is the tool that starts a sub-agent.
const ToolSpawn = "spawn"

// ModeWait is the Mode of a spawn whose result is the sub-agent's answer. In
// any other the call returns while the sub-agent works.
const ModeWait = "wait"

// SubagentUsage records the telemetry a spawn call reports in its ToolResult
// metadata, so D2.L4 (spawn latency) and D3.C1 (total cost including
// sub-agents) are computed from the trace without extra model tokens.
type SubagentUsage struct {
	// Usage is the tokens of all its requests together, and PeakInputTokens the
	// largest prompt of one.
	models.Usage

	PeakInputTokens uint64 `json:"peak_input_tokens,omitempty"`

	SessionID string `json:"session_id,omitempty"`
	Mode      string `json:"mode,omitempty"`
	// Model is the model the spawned Session ran on, and Rates its prices when
	// it is not the trial's.
	Model          string         `json:"model,omitempty"`
	Rates          *catalog.Rates `json:"rates,omitempty"`
	Status         string         `json:"status,omitempty"`
	SpawnLatencyMS *float64       `json:"spawn_latency_ms,omitempty"`
	Turns          int            `json:"turns,omitempty"`
	ToolCalls      int            `json:"tool_calls,omitempty"`
}

// Waited reports whether the spawn returned with the sub-agent's answer. A
// record made before the modes names none, and waited.
func (u SubagentUsage) Waited() bool { return u.Mode == "" || u.Mode == ModeWait }

// Reported reports whether the spawn told of the sub-agent's requests.
func (u SubagentUsage) Reported() bool { return u.Turns > 0 || u.Usage != models.Usage{} }

// Refused reports whether the call is known to have been turned away before
// its tool ran.
func (c Call) Refused() bool {
	return c.Executed != nil && !*c.Executed && c.Status != StatusOK
}

// Ended reports whether the call ended as status says.
func (c Call) Ended(status CallStatus) bool {
	if status == StatusRefused {
		return c.Refused()
	}
	return c.Status == status
}

// Final is how the trial ended.
type Final struct {
	// Text is the last text the model wrote.
	Text string `json:"text,omitempty"`
	// Status is how the Run ended: completed, failed, canceled or
	// deadline_exceeded. Empty is a Run whose end was never seen.
	Status string `json:"status,omitempty"`
	// Cause is the error code of a Run that did not complete.
	Cause string `json:"cause,omitempty"`
}

// StatusCompleted is the Final status of a Run that ended as done.
const StatusCompleted = "completed"

// Process is what the agent's process used.
type Process struct {
	WallSeconds *float64 `json:"wall_seconds,omitempty"`
	// WaitedSeconds is the part of WallSeconds that the provider had the agent
	// wait before it sent a request again, absent when it had no wait.
	WaitedSeconds *float64 `json:"waited_seconds,omitempty"`
	// PeakRSSBytes is the peak resident memory of the agent's process, from
	// its rusage.
	PeakRSSBytes *int64 `json:"peak_rss_bytes,omitempty"`
	// TimedOut is set when the trial was stopped at its time limit, in which
	// WaitedSeconds do not count.
	TimedOut bool `json:"timed_out,omitempty"`
}

// Env is the setting the trial ran in.
type Env struct {
	// Date is when the trial started, in RFC 3339.
	Date string `json:"date,omitempty"`
	OS   string `json:"os,omitempty"`
	Arch string `json:"arch,omitempty"`
	// Commit is the commit the agent's binary was built from, with "+dirty"
	// when it held changes not committed.
	Commit string `json:"commit,omitempty"`
	// Variant is the name the run gave what it tries, such as a change of
	// prompt or of a setting.
	Variant string `json:"variant,omitempty"`
	Agent   string `json:"agent,omitempty"`
	Model   string `json:"model,omitempty"`
	Effort  string `json:"effort,omitempty"`
	// Parallel is the most trials that ran at once while this one ran,
	// itself among them; 0 is a trial from before it was recorded.
	Parallel int `json:"parallel,omitempty"`
	// Rates are the prices the trial's cost is taken at, kept so that an old
	// result reads the same after a price changes.
	Rates *catalog.Rates `json:"rates,omitempty"`
}
