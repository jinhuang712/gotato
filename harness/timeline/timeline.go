// Package timeline folds the Events of one Session into the state a Client
// shows: the conversation as items, the Run in flight and what it does, the
// semantic state the Agent reports, the queue of waiting messages, the ledger
// of files and tasks, and what the last request held.
//
// It is pure: it reads Events and keeps no goroutine, clock or I/O. A Client
// that reattaches and replays the stored Events from number 0 reaches the same
// state, with the same item IDs, without the deltas it missed.
package timeline

import (
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// ItemKind says what an Item of the conversation is.
type ItemKind string

// The kinds of Item.
const (
	ItemUser       ItemKind = "user"
	ItemThinking   ItemKind = "thinking"
	ItemReply      ItemKind = "reply"
	ItemTool       ItemKind = "tool"
	ItemNotice     ItemKind = "notice"
	ItemCompaction ItemKind = "compaction"
	ItemRunEnd     ItemKind = "run_end"
)

// Item is one entry of the conversation a Client shows. The fields that do not
// fit its Kind stay empty.
type Item struct {
	// ID is stable across Apply calls and unique in the State, so a view can use
	// it as a list key.
	ID   string
	Kind ItemKind
	// At is the time of the Event that made the Item.
	At time.Time

	// Source is where a user Item came from.
	Source core.MessageSource
	// Message is the message of a user Item, and StartsRun says it started
	// its Run: a Session goes back to such a message alone.
	Message   models.MessageID
	StartsRun bool
	// Files are the files handed over with a user Item. Its Text names them by
	// their marks, and leaves out the lines that tell the model their paths.
	Files []contract.Attachment
	// From is who sent a user Item that is not the person's: another Session, by
	// a message, a task or a report, or a schedule.
	From *contract.Sender
	// Text is what a user, thinking, reply or notice Item says, the result
	// text of a tool Item, and the Recap the model wrote of what a compaction
	// Item closed or merged, empty when it has none.
	Text string
	// Streaming is set on a thinking or reply Item while deltas still arrive.
	Streaming bool
	// Phase says what a reply Item is to the person: commentary on the way, or
	// the answer. It is empty while a text that its provider gave no phase
	// streams, until the model begins a tool call or the reply ends, and on
	// such a text of a reply that was cut off.
	Phase models.TextPhase
	// Labeled says the provider gave the Phase, so it is known from the first
	// word or the last, and not only by what followed the text.
	Labeled bool
	// Elapsed is how long a thinking Item thought (from reply_started to the
	// first text delta or the end of the reply), how long a reply Item was waited
	// for (from reply_started to its first text that is known), or how long a
	// compaction Item took.
	Elapsed time.Duration
	// CutOff is set on a reply an Interrupt cut: it stays in the conversation
	// and leaves the model's Context.
	CutOff bool
	// Model is the model that wrote a thinking or reply Item.
	Model string
	// Tool is the call of a tool Item.
	Tool *ToolCall
	// Rules are the rules the model was given when it made a thinking, reply
	// or tool Item, with those it was given no more. No Item changes its own.
	Rules []Rule
	// Moved is where the Session works from a user Item on, when that is
	// another place than before.
	Moved *Place
	// NoticeKind is the kind of a notice Item.
	NoticeKind string
	// Compaction is what a compaction Item replaced.
	Compaction *core.Compaction
	// Why says what a compaction Item was done for.
	Why core.CompactionWhy
	// Status and Cause say how a run_end Item's Run ended, and Error what its
	// error said, such as a provider's answer. Only a Run that did not complete
	// makes one, and one that completed with no word to the person.
	Status core.RunStatus
	Cause  models.ErrorCode
	Error  string
}

// OfModel reports whether the Item is something the model did or said: a tool
// call, its reasoning or a reply.
func (item *Item) OfModel() bool {
	return item.Kind == ItemTool || item.Kind == ItemThinking || item.Kind == ItemReply
}

// ToolState is where one tool call stands.
type ToolState string

// The states of a tool call.
const (
	ToolPending  ToolState = "pending"
	ToolRunning  ToolState = "running"
	ToolOK       ToolState = "ok"
	ToolFailed   ToolState = "failed"
	ToolBlocked  ToolState = "blocked"
	ToolCanceled ToolState = "canceled"
)

// MaxOutputBytes is how much live progress text a ToolCall keeps: the last
// 16 KiB.
const MaxOutputBytes = 16 << 10

// MaxSummaryRunes is the longest Summary of a call, and the longest Title of a
// Source, in characters.
const MaxSummaryRunes = 120

// ToolCall is one call the model made, as a tool Item shows it.
type ToolCall struct {
	CallID models.ToolCallID
	ToolID string
	// Args are the arguments as the model wrote them.
	Args []byte
	// Summary is one line from the arguments that says what the call is about,
	// or empty when none does.
	Summary string
	State   ToolState
	// Output is the live progress text while the call runs, at most the last
	// MaxOutputBytes.
	Output string
	// Metadata are the facts the result carries.
	Metadata map[string]string
	Elapsed  time.Duration
	// Whole is how many bytes the result has in full when the Item's Text holds
	// its start alone, and 0 when it holds all of it.
	Whole int
	// Interrupted is set on a call whose result was lost when the Instance that
	// ran it stopped. One in state ToolOK had ended, and its result alone is
	// not there; of any other, whether it took effect is unknown.
	Interrupted bool
	// endedByRun is set while the State is the end of the call's Run and
	// not a result of its own.
	endedByRun bool
	// Started is when the call began to run.
	Started time.Time
}

// Activity says what a Run does at the moment.
type Activity string

// The activities of a Run.
const (
	ActivityIdle         Activity = "idle"
	ActivityCompacting   Activity = "compacting"
	ActivityWaitingModel Activity = "waiting_model"
	// ActivityWaitingProvider is a request that the provider refused, or whose
	// reply broke off, until the model answers the one that goes out again.
	ActivityWaitingProvider  Activity = "waiting_provider"
	ActivityStreamingReply   Activity = "streaming_reply"
	ActivityRunningTool      Activity = "running_tool"
	ActivityWaitingSubagents Activity = "waiting_subagents"
)

// Run is the Run in flight, or the last one.
type Run struct {
	ID       models.RunID
	Running  bool
	Activity Activity
	// StartedAt and EndedAt are the times of run_started and run_ended.
	StartedAt, EndedAt time.Time
	Turns, ToolCalls   int
	// Status is running while the Run goes on, and then how it ended.
	Status core.RunStatus
}

// Queued is a message of the person that waits for its point in the Run, or was
// dropped before it got there.
type Queued struct {
	ID     models.MessageID
	Source core.MessageSource
	// Text is the message as the person wrote it, which is the marks of its files
	// when it holds these alone, and Files the files handed over with it.
	Text  string
	Files []contract.Attachment
	At    time.Time
	// Why says why a dropped message was dropped.
	Why core.DropWhy
}

// Ledger is what the tool calls that ended ok did.
type Ledger struct {
	// Changed are the files changed, by path, in order of first change.
	Changed []FileChange
	// ChangedMore is how many files a command changed beyond those it names:
	// the most any one command counted, since two commands may count the same
	// files.
	ChangedMore int
	// Read are the paths read, in order of first read, each once.
	Read []string
	// Tasks are the background tasks started.
	Tasks []TaskRef
	// Skills are the skills loaded, each once.
	Skills []string
	// MCPServers are the MCP servers whose tools were called, each once, in
	// order of first call (contract.MCPToolOf).
	MCPServers []string
	// Sources are the pages read with the web fetch tool and the searches made
	// with the web search tool, each once, in order of first use.
	Sources []Source
}

// Source is a page the web fetch tool read or a search the web search tool
// made: a page has an Address, a search has Words, and the other is empty.
// A page may have a Title.
type Source struct {
	// Address is the address the model gave, with https added when it gave
	// no scheme, as the tool reads it.
	Address string
	// Title is the title the page stated, on one line and at most
	// MaxSummaryRunes long, or empty when it stated none.
	Title string
	// Words are what was searched for.
	Words string
}

// FileChange is what the calls did to one file: the lines added and removed,
// summed, whether one of them created it, and whether the last one deleted
// it. A command's change counts no lines.
type FileChange struct {
	Path           string
	Added, Removed int
	Created        bool
	Deleted        bool
}

// TaskRef names a background task a command started.
type TaskRef struct {
	ID      string
	PID     int
	Log     string
	Command string
}

// Context is what the last request held, from the last context_built, and
// what the last Turn used.
type Context struct {
	// These are the sizes of the parts of the request, by their kind, in the
	// provider's tokens: the estimates at Contents.Rate, or the estimates alone
	// while the provider has counted no request.
	SystemTokens, ToolDefsTokens, SegmentsTokens, HistoryTokens, ToolResultsTokens, NoticeTokens int
	// TotalTokens is the size of the request in the same tokens: the provider's
	// count of it once there is one. The parts are rounded one by one, so their
	// sum can be a few tokens off.
	TotalTokens int
	// PrefixHash tells one prefix that a provider can cache from another.
	PrefixHash string
	// PrefixStable is set when PrefixHash equals the one before it.
	PrefixStable bool
	// Compactions counts the compactions so far.
	Compactions int
	// Usage is what the last Turn used.
	Usage models.Usage
}
