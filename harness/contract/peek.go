package contract

import "time"

// ToolPeek reads what another Session in the same collaboration group has said and done.
const ToolPeek = "peek"

// The entries of a page when PeekArgs names no Limit, and the most it may name.
const (
	PeekDefaultLimit = 10
	PeekMaxLimit     = 50
)

// PeekArgs are the arguments of ToolPeek.
type PeekArgs struct {
	ToolCallRecapArgs
	SessionID string  `json:"session_id" description:"Session to read, within the current collaboration group"`
	Limit     int     `json:"limit,omitempty" description:"Default: 10, at most 50. Most entries to return; fewer entries show more of each long text"`
	Before    *uint64 `json:"before,omitempty" description:"Return the latest entries older than this sequence: the before of an earlier page. Not with after or follow"`
	After     *uint64 `json:"after,omitempty" description:"Return the earliest entries newer than this sequence: the after of an earlier page. Not with before"`
	Follow    bool    `json:"follow,omitempty" description:"Wait up to 30 seconds for an entry newer than after, or newer than now when after is left out. Returns at once when there is one"`
}

// The roles of a PeekEntry.
const (
	// PeekRoleUser is a message the Session was sent.
	PeekRoleUser = "user"
	// PeekRoleAssistant is a reply of the Session, with the tools it called.
	PeekRoleAssistant = "assistant"
	// PeekRoleToolResult is the result of one tool call.
	PeekRoleToolResult = "tool_result"
	// PeekRoleRunError is the end of a Run that did not complete.
	PeekRoleRunError = "run_error"
)

// PeekPage is the answer of ToolPeek: entries of the conversation as it stands,
// oldest first. Before and After are named as the arguments they are passed to.
type PeekPage struct {
	SessionID string      `json:"session_id"`
	Entries   []PeekEntry `json:"entries"`
	// HasOlder says there are entries before these. Before reads them, and is
	// absent when there are none.
	HasOlder bool   `json:"has_older"`
	Before   uint64 `json:"before,omitempty"`
	// HasNewer says there were entries after these when the page was read.
	// After reads them, or follows the Session from here when there are none.
	HasNewer bool   `json:"has_newer"`
	After    uint64 `json:"after"`
}

// PeekEntry is one stored entry of the conversation. Text that was cut ends
// with a line that says so.
type PeekEntry struct {
	// Sequence is the entry's place in the Session. Sequences grow and have
	// gaps, where the Session stored something that is not conversation.
	Sequence uint64    `json:"sequence"`
	At       time.Time `json:"at"`
	Role     string    `json:"role"`
	// From is the Session that sent a user message, when one did.
	From string `json:"from,omitempty"`
	// Tool is the tool a result is of. CallSequence is the entry that called
	// it, and CallNumber the call's place in that entry, from 1.
	Tool         string `json:"tool,omitempty"`
	CallSequence uint64 `json:"call_sequence,omitempty"`
	CallNumber   int    `json:"call_number,omitempty"`
	// Status is how a tool call or a Run ended, or the Run a user message
	// reports on.
	Status string `json:"status,omitempty"`
	Text   string `json:"text,omitempty"`
	// Incomplete says the reply was cut off while it was written.
	Incomplete bool           `json:"incomplete,omitempty"`
	ToolCalls  []PeekToolCall `json:"tool_calls,omitempty"`
	// ToolCallsOmitted is how many more tools the reply called after those in
	// ToolCalls, when a page cannot hold them all.
	ToolCallsOmitted int `json:"tool_calls_omitted,omitempty"`
}

// PeekToolCall is one tool call of a reply. Arguments are its JSON, as text.
type PeekToolCall struct {
	Tool      string `json:"tool"`
	Arguments string `json:"arguments,omitempty"`
}
