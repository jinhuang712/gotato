package record

import (
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

// Info is the listing view of a Record: the columns a store may index and a
// service lists. It carries nothing a rebuild of the Session needs.
// A writer passes it with every write (Header.Info), so a store can list
// Sessions without reading their logs.
type Info struct {
	ID        string            `json:"id"`
	ParentID  string            `json:"parent_id,omitempty"`
	CreatedAt time.Time         `json:"created_at"`
	UpdatedAt time.Time         `json:"updated_at"`
	Messages  int               `json:"messages"`
	Runs      int               `json:"runs"`
	Usage     models.Usage      `json:"usage"`
	Metadata  map[string]string `json:"metadata,omitempty"`
	// LastRun is how the Session's last Run ended. It is nil before one has,
	// while a Run goes, and for a Run that ended in the Session this one was
	// copied from.
	LastRun *RunInfo `json:"last_run,omitempty"`
	// LastReply is the start of the last text the Model wrote in LastRun: at
	// most 1,000 bytes, with no white space at its ends.
	LastReply string `json:"last_reply,omitempty"`
}

// RunInfo is the per-Run record kept in a Record: what its RunStarted and
// RunEnded Events say.
type RunInfo struct {
	RunID  models.RunID   `json:"run_id"`
	Status core.RunStatus `json:"status"`
	// Error is the code of what ended the Run, RunEnded.Cause, and not its
	// text: empty for a Run that completed.
	Error      string       `json:"error,omitempty"`
	StartedAt  time.Time    `json:"started_at"`
	EndedAt    time.Time    `json:"ended_at,omitzero"`
	Turns      uint32       `json:"turns"`
	ToolCalls  uint32       `json:"tool_calls"`
	Usage      models.Usage `json:"usage"`
	StopReason string       `json:"stop_reason,omitempty"`
	// RequestID is the caller's identifier of the request that started the
	// Run (RunStarted.RequestID).
	RequestID string `json:"request_id,omitempty"`
}

// Header is what a Record hands out with every batch of Entries, and what a
// load returns from the last one: the Record's identity and its listing
// columns. A store keeps all of it as it is, and reads none of it but Epoch.
type Header struct {
	// Epoch is the Record's identity as a log (Record.RecordEpoch). It is
	// required: a write that names none is refused. Append compares it with
	// the stored Record's before it checks the position.
	Epoch string `json:"epoch"`
	// Info is the listing columns, and only those.
	Info Info `json:"info"`
}

// Loaded is what a store returns from one read of a Record (Records.Load), and
// what fromLoaded rebuilds the Record from: the facts, the segment_closed
// Entries before them, the position of the last Entry, and the Header of the
// last write.
type Loaded struct {
	// Entries are the Entries of Layer fact from the last Checkpoint on, in
	// order.
	Entries []Entry
	// Segments are the segment_closed Entries from before the Checkpoint
	// Entries start at, in order. The Checkpoint lists the Segments it uses by
	// number, and these Entries hold their Messages.
	Segments []Entry
	// Seq is the position of the last Entry the store holds.
	Seq    uint64
	Header Header
}
