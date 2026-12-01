package gotato

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"maps"
	"strings"
	"sync/atomic"

	"github.com/jinhuang712/gotato/core"
)

// SessionID names a Session. It stays the same wherever the Session is loaded.
type SessionID = core.SessionID

// RunID names one Run of a Session.
type RunID = core.RunID

// TurnNumber counts the Turns of a Run, from 1.
type TurnNumber = core.TurnNumber

// MessageID names a Message in the Transcript.
type MessageID = core.MessageID

// ToolCallID names one Tool call, and the ToolResult that answers it.
type ToolCallID = core.ToolCallID

// Role says who a Message is from.
type Role = core.Role

// The roles of a Message: the user's, the Model's, a Tool Result, and a
// notice of a runtime fact the user did not say.
const (
	RoleUser       = core.RoleUser
	RoleAssistant  = core.RoleAssistant
	RoleToolResult = core.RoleToolResult
	RoleNotice     = core.RoleNotice
)

// ContentKind says what a ContentPart holds.
type ContentKind = core.ContentKind

// The kinds of ContentPart.
const (
	ContentKindText      = core.ContentKindText
	ContentKindReasoning = core.ContentKindReasoning
	ContentKindImage     = core.ContentKindImage
	ContentKindJSON      = core.ContentKindJSON
)

// ContentPart is one piece of a Message or a ToolResult: text, reasoning, an
// image or JSON.
type ContentPart = core.ContentPart

// Message is one entry in the Transcript: user input, an assistant reply, a
// tool result or a notice.
type Message = core.Message

// UserMessage returns a user Message of one text Part.
func UserMessage(text string) core.Message { return core.UserMessage(text) }

// AssistantMessage returns an assistant Message of one text Part.
func AssistantMessage(text string) core.Message { return core.AssistantMessage(text) }

// TextOf returns what a message says: its text Parts, in order.
func TextOf(m core.Message) string { return core.TextOf(m) }

// ReasoningOf returns a message's reasoning Parts' text, in order.
func ReasoningOf(m core.Message) string { return core.ReasoningOf(m) }

// ToolCall is a call the Model made to a Tool: the Tool's ID and the JSON
// Arguments.
type ToolCall = core.ToolCall

// ToolResultStatus says how a Tool call ended.
type ToolResultStatus = core.ToolResultStatus

// The statuses of a ToolResult.
const (
	ToolResultStatusOK       = core.ToolResultStatusOK
	ToolResultStatusBlocked  = core.ToolResultStatusBlocked
	ToolResultStatusFailed   = core.ToolResultStatusFailed
	ToolResultStatusCanceled = core.ToolResultStatusCanceled
)

// ToolResult is what a Tool call returned, committed as a Message of the role
// RoleToolResult.
type ToolResult = core.ToolResult

// Usage counts tokens for one model call or an aggregate of calls.
type Usage = core.Usage

// StopReason is why a model call or a Turn stopped.
type StopReason = core.StopReason

// The stop reasons. The empty StopReason means no model call ended the Message.
const (
	StopReasonEndTurn   = core.StopReasonEndTurn
	StopReasonToolCalls = core.StopReasonToolCalls
	StopReasonMaxTokens = core.StopReasonMaxTokens
	StopReasonError     = core.StopReasonError
	StopReasonCutOff    = core.StopReasonCutOff
)

// NoticeSource says who wrote a notice.
type NoticeSource = core.NoticeSource

// The writers of a notice: the runtime itself, or a service or an extension.
const (
	NoticeSourceGotato  = core.NoticeSourceGotato
	NoticeSourceService = core.NoticeSourceService
)

// NoticeInfo is what a Message of the role RoleNotice says about itself.
type NoticeInfo = core.NoticeInfo

// SpilledResult marks a Tool Result whose full text is a tool_result_spilled
// Entry of the Record.
type SpilledResult = core.SpilledResult

// RunStatus is how a Run stands: running, or how it ended.
type RunStatus string

// The statuses of a Run. Every status but RunStatusRunning is final.
const (
	RunStatusRunning          RunStatus = "running"
	RunStatusCompleted        RunStatus = "completed"
	RunStatusCanceled         RunStatus = "canceled"
	RunStatusDeadlineExceeded RunStatus = "deadline_exceeded"
	RunStatusFailed           RunStatus = "failed"
)

// RunMetrics counts what a Run did.
type RunMetrics struct {
	ElapsedMS      float64 `json:"elapsed_ms"`
	Turns          uint32  `json:"turns"`
	ToolCalls      uint32  `json:"tool_calls"`
	TextBytes      uint64  `json:"text_bytes"`
	ReasoningBytes uint64  `json:"reasoning_bytes"`
}

// RunResult is the settled result of a Run: its status, its final Message and
// its total Usage. Error is set when the Run did not complete.
type RunResult struct {
	RunID        core.RunID         `json:"run_id"`
	Status       RunStatus          `json:"status"`
	FinalMessage *core.Message      `json:"final_message,omitempty"`
	Usage        core.Usage         `json:"usage,omitzero"`
	Metrics      RunMetrics         `json:"metrics"`
	Error        *core.RuntimeError `json:"error,omitempty"`
}

// Clone returns a deep copy of r: its FinalMessage and Error are not shared
// with r.
func (r RunResult) Clone() RunResult {
	out := r
	if r.FinalMessage != nil {
		m := r.FinalMessage.Clone()
		out.FinalMessage = &m
	}
	if r.Error != nil {
		e := *r.Error
		e.Details = maps.Clone(r.Error.Details)
		out.Error = &e
	}
	return out
}

// nextID returns "<prefix>-<8 hex process nonce><counter hex>". The nonce is
// drawn once per process from crypto/rand, so IDs stay unique across
// restarts and across processes that share one Session store, while the
// counter keeps them ordered and cheap within a process.
func nextID(prefix string) string {
	id := globalID.Add(1)
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], id)
	return prefix + "-" + processNonce + strings.TrimLeft(hex.EncodeToString(buf[:]), "0")
}

var globalID atomic.Uint64

var processNonce = func() string {
	var buf [4]byte
	if _, err := rand.Read(buf[:]); err != nil {
		panic("gotato: crypto/rand failed: " + err.Error())
	}
	return hex.EncodeToString(buf[:])
}()

func addUsage(total, current core.Usage) core.Usage {
	total.InputTokens += current.InputTokens
	total.OutputTokens += current.OutputTokens
	total.TotalTokens += current.TotalTokens
	total.CacheReadTokens += current.CacheReadTokens
	total.CacheWriteTokens += current.CacheWriteTokens
	return total
}
