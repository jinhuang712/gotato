package contract

import (
	"fmt"
	"strconv"
	"strings"
)

// Tool IDs for multi-agent delegation and cross-session messaging.
const (
	// ToolSpawn starts a lightweight parallel Session (wait, notify, detach, or scheduled).
	ToolSpawn = "spawn"
	// ToolSend delivers a message to another Session in the same collaboration group.
	ToolSend = "send"
)

// ToolResult metadata keys emitted by spawn and send.
const (
	// MetaSessionID names the Session created or targeted by a spawn call.
	MetaSessionID = "session_id"
	// MetaSpawnMode records the delivery mode of a spawn call (wait, notify, detach).
	MetaSpawnMode = "spawn_mode"
	// MetaScheduleID names the schedule created by a delayed or recurring spawn call.
	MetaScheduleID = "schedule_id"
	// MetaTarget names the recipient Session of a send call.
	MetaTarget = "target"
	// MetaDelivery names how a send call was delivered (steer, interrupt, queue).
	MetaDelivery = "delivery"
	// MetaExpect names whether a send call asked for a reply (notify_only, must_respond).
	MetaExpect = "expect"
	// MetaRunStatus records how a synchronous spawned Run ended.
	MetaRunStatus = "run_status"
)

// Session metadata keys owned internally by the harness for multi-agent orchestration.
const (
	// SessionCollabGroup identifies the collaboration group a Session belongs to.
	SessionCollabGroup = "collab_group"
	// SessionSpawnMode records how a spawned Session relates to its caller (wait, notify, detach).
	SessionSpawnMode = "spawn_mode"
	// SessionSpawnDepth records automatic spawn nesting depth (decimal integer).
	SessionSpawnDepth = "spawn_depth"
	// SessionSpawnCall records the originating parent tool call ID.
	SessionSpawnCall = "spawn_call"
	// SessionNotified marks a completed notify Session whose completion was delivered to its parent.
	SessionNotified = "notified"
	// SessionHumanStopped marks a Session whose Run was explicitly stopped by a Client abort.
	SessionHumanStopped = "human_stopped"
	// SessionNoSubagents disables spawn and send tools and removes them from the system instruction.
	SessionNoSubagents = "no_subagents"
	// SessionSpawnOutput records the output suppression mode of a spawned Session (e.g. "none").
	SessionSpawnOutput = "spawn_output"
)

// Spawn modes.
const (
	SpawnModeWait   = "wait"
	SpawnModeNotify = "notify"
	SpawnModeDetach = "detach"
)

// Spawn context modes.
const (
	SpawnContextFresh = "fresh"
	SpawnContextFork  = "fork"
)

// SpawnOutputNone suppresses the spawned Session's reply body so only completion status is reported.
const SpawnOutputNone = "none"

// Send delivery modes.
const (
	SendDeliverySteer     = "steer"
	SendDeliveryInterrupt = "interrupt"
	SendDeliveryQueue     = "queue"
)

// Send response expectations.
const (
	SendExpectNotifyOnly  = "notify_only"
	SendExpectMustRespond = "must_respond"
)

// SpawnArgs are the arguments of ToolSpawn.
type SpawnArgs struct {
	ToolCallRecapArgs
	Prompt    string `json:"prompt" description:"Clear task instructions and expected output for the spawned Session"`
	Mode      string `json:"mode,omitempty" enum:"wait,notify,detach" description:"Default: wait (or notify when after/every/cron is set). wait runs inline and returns the reply; notify runs in the background and reports back when done; detach creates an independent top-level Session with no callback"`
	Context   string `json:"context,omitempty" enum:"fresh,fork" description:"Default: fresh. fresh starts a clean Session; fork inherits this Session's history and prompt cache prefix"`
	After     string `json:"after,omitempty" description:"Optional one-shot delay before running (e.g. '10m', '2h'); 0 tokens while waiting"`
	Every     string `json:"every,omitempty" description:"Optional recurring interval (e.g. '30m', '6h'); mutually exclusive with after and cron"`
	Cron      string `json:"cron,omitempty" description:"Optional 5-field cron expression in local time (e.g. '0 9 * * *'); mutually exclusive with after and every"`
	Effort    string `json:"effort,omitempty" description:"Optional reasoning effort override supported by the model"`
	Workspace string `json:"workspace,omitempty" description:"Optional workspace directory override; defaults to the caller's workspace"`
	Output    string `json:"output,omitempty" description:"Optional reply constraint: omit for one concise final reply; pass 'none' to suppress the reply body and report completion status only; or specify a required output format (e.g. 'JSON: {path, line}' or 'one line: PASS|FAIL')"`
}

// SendArgs are the arguments of ToolSend.
type SendArgs struct {
	ToolCallRecapArgs
	To       string `json:"to" description:"Target session_id within the current collaboration group"`
	Message  string `json:"message" description:"Message to deliver to the target Session"`
	Delivery string `json:"delivery,omitempty" enum:"steer,interrupt,queue" description:"Default: steer. steer enters at the next Turn boundary; interrupt cuts an in-flight model call; queue waits until the current Run settles"`
	Expect   string `json:"expect,omitempty" enum:"notify_only,must_respond" description:"Default: notify_only. notify_only tells the recipient no reply is needed; must_respond tells the recipient to reply back via send"`
}

// AgentEnvelopeKind identifies harness-framed inter-session messages.
const (
	AgentEnvelopeMessage  = "agent_message"
	AgentEnvelopeCallback = "spawn_callback"
	AgentEnvelopeSchedule = "scheduled_run"
)

// AgentEnvelope holds parsed metadata and body of a harness-framed inter-session message.
type AgentEnvelope struct {
	Kind   string `json:"kind"`
	From   string `json:"from,omitempty"`
	Expect string `json:"expect,omitempty"`
	Status string `json:"status,omitempty"`
	Body   string `json:"body"`
}

// FormatAgentMessage formats a cross-session send payload without using system-role notices.
func FormatAgentMessage(from, expect, body string) string {
	hint := "Notification only — no reply back is needed."
	if expect == SendExpectMustRespond {
		hint = fmt.Sprintf("Reply expected — respond to %s using send(to=%q, message=...) when ready.", from, from)
	}
	return fmt.Sprintf("[agent_message from=%s expect=%s]\n(%s)\n\n%s", from, expect, hint, body)
}

// FormatSpawnCallback formats a completed background notify Session result for its caller.
func FormatSpawnCallback(childID, status, body string) string {
	return fmt.Sprintf("[spawn_callback session=%s status=%s]\n%s", childID, status, body)
}

// FormatScheduledPrompt formats a scheduled trigger prompt so the model knows it was triggered on schedule.
func FormatScheduledPrompt(scheduleID, expr, prompt string) string {
	return fmt.Sprintf("[scheduled_run schedule=%s expr=%q]\n%s", scheduleID, expr, prompt)
}

// ParseAgentEnvelope extracts an AgentEnvelope when text begins with a harness envelope header.
func ParseAgentEnvelope(text string) (AgentEnvelope, bool) {
	first, rest, ok := strings.Cut(text, "\n")
	if !ok || !strings.HasPrefix(first, "[") || !strings.HasSuffix(first, "]") {
		return AgentEnvelope{}, false
	}
	inner, exprVal := extractEnvelopeExpr(first[1 : len(first)-1])
	fields := strings.Fields(inner)
	if len(fields) == 0 || !isAgentEnvelopeKind(fields[0]) {
		return AgentEnvelope{}, false
	}
	env := AgentEnvelope{Kind: fields[0], Status: exprVal, Body: strings.TrimSpace(rest)}
	parseEnvelopeFields(fields[1:], &env)
	if env.Kind == AgentEnvelopeMessage {
		env.Body = stripEnvelopeHint(env.Body)
	}
	return env, true
}

func extractEnvelopeExpr(inner string) (rest, expr string) {
	prefix, rawExpr, hasExpr := strings.Cut(inner, " expr=")
	if !hasExpr {
		return inner, ""
	}
	if unquoted, err := strconv.Unquote(rawExpr); err == nil {
		return prefix, unquoted
	}
	return prefix, rawExpr
}

func isAgentEnvelopeKind(kind string) bool {
	return kind == AgentEnvelopeMessage || kind == AgentEnvelopeCallback || kind == AgentEnvelopeSchedule
}

func parseEnvelopeFields(fields []string, env *AgentEnvelope) {
	for _, kv := range fields {
		k, v, has := strings.Cut(kv, "=")
		if !has {
			continue
		}
		switch k {
		case "from", "session", "schedule":
			env.From = v
		case "expect":
			env.Expect = v
		case "status":
			env.Status = v
		}
	}
}

func stripEnvelopeHint(body string) string {
	if _, afterHint, has := strings.Cut(body, "\n\n"); has && strings.HasPrefix(body, "(") {
		return strings.TrimSpace(afterHint)
	}
	return body
}
