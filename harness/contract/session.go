package contract

import "time"

// CodeNoKey is the code of the error a Prompt gets when no provider has a
// key.
const CodeNoKey = "no_api_key"

// CodeNoRoute is the code of the 404 for a path that no route of the Daemon
// serves, such as one that only a newer Daemon has.
const CodeNoRoute = "no_route"

// The states of SessionInfo.Pause.
const (
	// PausePausing is a Run that is asked to pause while work in flight
	// finishes.
	PausePausing = "pausing"
	// PausePaused is a Run that does nothing until it is resumed.
	PausePaused = "paused"
)

// SessionInfo is one Session in the list.
type SessionInfo struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Workspace string `json:"workspace"`
	Parent    string `json:"parent,omitempty"`
	SpawnMode string `json:"spawn_mode,omitempty"`
	// SpawnCall is the ID of the spawn call in Parent that started the Session.
	// A Client finds the Session of a call by it while the call still runs.
	SpawnCall   string `json:"spawn_call,omitempty"`
	CollabGroup string `json:"collab_group,omitempty"`
	NoSubagents bool   `json:"no_subagents,omitempty"`
	// Locked says that the Session is a helper which takes no messages. A Client
	// can still pause and stop it.
	Locked bool `json:"locked,omitempty"`
	// MCPOff names the MCP servers that are off for this Session alone.
	MCPOff    []string  `json:"mcp_off,omitempty"`
	Model     string    `json:"model,omitempty"`
	Effort    string    `json:"effort,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	Messages  int       `json:"messages"`
	Running   bool      `json:"running"`
	// Pause is PausePausing or PausePaused while the Run is held, and empty
	// otherwise. Running stays true, since the Run has not ended. It tells of the
	// Runs of this Daemon and of the others on the same desk; one on a remote
	// Instance, reached by HTTP forwarding, shows as Running alone.
	Pause string `json:"pause,omitempty"`
	// Helpers counts the background helpers this Session started whose report
	// has not reached it yet.
	Helpers int `json:"helpers,omitempty"`
	// Last is how the last Run ended. It is nil before one has and while one
	// goes.
	Last *LastRun `json:"last,omitempty"`
	// Metadata holds caller-supplied key/value pairs attached to the Session.
	Metadata map[string]string `json:"metadata,omitempty"`
}

// IsHelper reports whether the Session is an inline or background helper
// hidden from top-level conversation lists.
func (s SessionInfo) IsHelper() bool {
	return s.SpawnMode == SpawnModeWait || s.SpawnMode == SpawnModeNotify
}

// HelperList is the answer of GET RouteHelpers, the oldest first: the helpers
// a Session spawned (IsHelper) and those they spawned. A detached Session is a
// conversation of its own and is not among them.
type HelperList struct {
	Helpers []Helper `json:"helpers"`
}

// Helper is one helper and what it has used, so far while it runs.
type Helper struct {
	SessionInfo

	// Usage is by model, since a helper can run on another model than its
	// caller. It holds the requests of compactions too.
	Usage []ModelUsage `json:"usage,omitempty"`
	// WorkedMS is how long its Runs that ended took together.
	WorkedMS int64 `json:"worked_ms,omitempty"`
}

// ModelUsage is what the requests to one model used together.
type ModelUsage struct {
	Model            string `json:"model"`
	Requests         int    `json:"requests"`
	InputTokens      uint64 `json:"input_tokens"`
	OutputTokens     uint64 `json:"output_tokens"`
	CacheReadTokens  uint64 `json:"cache_read_tokens,omitempty"`
	CacheWriteTokens uint64 `json:"cache_write_tokens,omitempty"`
	// Cost is in US dollars at the prices of the Catalog, each request at the
	// tier of its own size. Priced is false when the model has no known price.
	Cost   float64 `json:"cost,omitempty"`
	Priced bool    `json:"priced,omitempty"`
}

// LastRun is how one Run ended, and what it answered.
type LastRun struct {
	// Status is the one run_ended gives: completed, canceled,
	// deadline_exceeded or failed.
	Status    string    `json:"status"`
	StartedAt time.Time `json:"started_at"`
	EndedAt   time.Time `json:"ended_at"`
	// Reply is the start of the last text the model wrote in the Run, as it
	// wrote it, in Markdown.
	Reply string `json:"reply,omitempty"`
	// Error is the code of what failed, and CauseInterrupted for a Run that its
	// Daemon left unfinished.
	Error string `json:"error,omitempty"`
}

// SessionList is the answer of GET RouteSessions, most recently updated first.
type SessionList struct {
	Sessions []SessionInfo `json:"sessions"`
	// Next is the opaque cursor for the next page, or empty after the last page.
	Next string `json:"next,omitempty"`
}

// NewSession is the body of POST RouteSessions.
type NewSession struct {
	// ID names the Session explicitly when non-empty. Empty generates one.
	ID string `json:"id,omitempty"`
	// Workspace is the workspace the Session works in: a folder or named
	// Workspace on a desk, a logical identifier on a server, or empty.
	Workspace string `json:"workspace,omitempty"`
	// Parent is the Session this one was spawned by, if any.
	Parent string `json:"parent,omitempty"`
	// Model is the initial model, named as in Prompt. Empty uses the Catalog's default.
	Model string `json:"model,omitempty"`
	// Effort is the initial reasoning effort. Empty uses a default the model takes.
	Effort string `json:"effort,omitempty"`
	// NoSubagents disables the spawn, send, peek and control tools for this Session.
	NoSubagents bool `json:"no_subagents,omitempty"`
	// Metadata holds caller-supplied key/value pairs attached to the Session
	// on creation. Reserved runtime and harness keys are refused.
	Metadata map[string]string `json:"metadata,omitempty"`
}

// Prompt is the body of POST RoutePrompt. An empty Model or Effort keeps what
// the Session used last, or the Catalog's default for a new Session. Model
// is "<provider>/<model>"; one with no provider is the model of the first
// connected provider that has it.
type Prompt struct {
	// RequestID identifies this submission in run_started on the shared Session
	// stream. It does not deduplicate repeated submissions.
	RequestID string `json:"request_id,omitempty"`
	Text      string `json:"text"`
	Model     string `json:"model,omitempty"`
	Effort    string `json:"effort,omitempty"`
	// Before is the ID of an earlier message that started a Run. The Session
	// goes back to where it stood before that message, and Text is sent in its
	// place. What came after it stays in the Record, and the files stay as
	// they are. It is refused while a Run goes.
	Before string `json:"before,omitempty"`
	// After is such a message too, set in place of Before: the Session first
	// goes back to where it stood once the Run that message started had ended,
	// so the prompt goes on from the end of a part that was left behind.
	After string `json:"after,omitempty"`
	// Attachments are the files Text names.
	Attachments []Attachment `json:"attachments,omitempty"`
}

// The kinds of a Message, as the runtime names them.
const (
	// MessageSteer is taken at the next Turn.
	MessageSteer = "steer"
	// MessageFollowUp is taken where the Run would settle.
	MessageFollowUp = "follow_up"
	// MessageInterrupt cuts the model call under way and is taken at once.
	MessageInterrupt = "interrupt"
)

// Fork is the body of POST RouteFork.
type Fork struct {
	// Before is the ID of a message that started a Run: the new Session holds
	// the history from before it. The Session that is forked stays as it is, and
	// its Run in flight goes on. Mutually exclusive with At.
	Before string `json:"before,omitempty"`
	// At is the Entry number (Event.Head().Number) of the Session's log to fork
	// at, inclusive: the new Session keeps Entries 1..At and settles an open
	// Run as interrupted when At lands in the middle of one. Mutually exclusive
	// with Before. Zero with empty Before copies the whole history, which is
	// refused while a Run goes.
	At uint64 `json:"at,omitempty"`
	// Workspace overrides the forked Session's working directory when non-empty.
	// Empty keeps the original Session's workspace unless DetachWorkspace is true.
	Workspace string `json:"workspace,omitempty"`
	// DetachWorkspace starts the forked Session unbound (no folder or named
	// Workspace) rather than inheriting the parent Session's workspace.
	DetachWorkspace bool `json:"detach_workspace,omitempty"`
	// Title sets a person-authored title for the forked Session when non-empty.
	// Empty appends " (fork)" to the original Session's title.
	Title string `json:"title,omitempty"`
	// NoSubagents disables the spawn, send, peek and control tools for the forked Session.
	NoSubagents bool `json:"no_subagents,omitempty"`
}

// Rename is the body of POST RouteTitle.
type Rename struct {
	Title string `json:"title"`
}

// SessionTitleBy is the key of a Session's metadata that says who set its
// title: TitleByPerson for a title the person gave, which the Agent's
// reports then leave as it is.
const SessionTitleBy = "title_by"

// TitleByPerson is the SessionTitleBy of a title the person gave.
const TitleByPerson = "person"

// Message is the body of POST RouteMessages. One that finds no Run in flight
// starts a Run of its own, with the RequestID, the Model and the Effort of a
// Prompt; a Run in flight that takes the message keeps its own.
type Message struct {
	Kind      string `json:"kind"`
	RequestID string `json:"request_id,omitempty"`
	Text      string `json:"text"`
	Model     string `json:"model,omitempty"`
	Effort    string `json:"effort,omitempty"`
	// Attachments are the files Text names.
	Attachments []Attachment `json:"attachments,omitempty"`
}

// Sent is the answer of POST RouteMessages.
type Sent struct {
	// MessageID names the queued message in the Session's stream.
	MessageID string `json:"message_id,omitempty"`
	// Queued is true when a Run in flight took the message into its queue,
	// and false when the message started a Run of its own.
	Queued bool `json:"queued"`
}

// Withdrawn is the answer of DELETE RouteMessage.
type Withdrawn struct {
	// Text is what the person wrote, and Attachments are the files it names.
	Text        string       `json:"text"`
	Attachments []Attachment `json:"attachments,omitempty"`
}
