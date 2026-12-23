package models

import "context"

// This file holds the package's Extensions: the interfaces a team implements to
// extend Gotato, with the values they are given. core/extensions_test.go of the
// root module fails when an exported interface or function type is declared in
// another file and is not listed there with a reason.

// Model is the interface Gotato calls for a reply, as a stream of events.
// Stream starts a call and returns its ModelStream, or an error when the call
// could not start. The ctx ends the call. Config says what the model is: its
// name, the facts the runtime reads (the context window, the prompt cache
// retention) and its default sampling. A wrapper that embeds a Model
// forwards Config with it, so a fact is never hidden by a wrapper that forgot
// to pass it on.
//
// A Model written by hand, a fake in a test for instance, returns the zero
// ModelConfig when it has nothing to state. That is a valid answer: no
// window, which reads as unknown, so compaction has no ceiling trigger and
// runs only when the provider refuses a request as too long; no retention;
// no default sampling.
type Model interface {
	Stream(ctx context.Context, request ModelRequest) (ModelStream, error)
	Config() ModelConfig
}

// ModelStream is the events of one model call. One goroutine reads it: Recv
// returns the next event, and io.EOF after the last. The caller always calls
// Close, which releases the call.
type ModelStream interface {
	Recv(ctx context.Context) (ModelEvent, error)
	Close() error
}

// Tool is one capability a Session can call. Spec describes it; Execute runs it.
//
// Spec is read when the Tool is resolved; return a stable value. The Session
// reads it once and keeps it: a root Tool's at NewSession, a ToolSource's Tools'
// at every Turn, a ToolSet's Tools' at every resolution. A host whose Tools
// change supplies them through a ToolSource or a ToolSet. A Tool that is nil,
// whose Spec panics or is invalid, or whose ID repeats another of its source
// fails its whole source: NewSession for a Tool of WithTools, the ToolSource or
// the ToolSet otherwise.
//
// Execute must honor ctx: the Session cancels it when the Run is aborted or the
// call passes its ToolCallDeadline. The call is then canceled, or fails with
// deadline_exceeded, its outcome unknown, and the Run goes on. A Tool that
// returns at once when ctx ends, with or without an error, has its Content and
// Metadata kept in that result, so it can hand back what it has so far. The
// Session waits at most half a second for it: a Tool that ignores ctx runs on
// in its goroutine until Execute returns, and its late result is dropped.
// progress may be called from Execute to report text while the call runs; the
// Session bounds how much it keeps. An error from Execute, or a panic, becomes a
// failed ToolResult; a Tool reports a failure it wants the Model to read by
// returning a ToolResult with a failed Status.
//
// An error's text is not sent on: it may carry a host, a query or a secret. The
// failed ToolResult says "tool failed" with a code, unless the error implements
// PublicError, whose text the Model and every subscriber may read.
type Tool interface {
	Spec() ToolSpec
	Execute(ctx context.Context, use ToolUse, progress ToolProgressFunc) (ToolResult, error)
}

// ToolSet is a named group of Tools from one source, such as an MCP server. It
// is a grouping, not the unit of use: the Model finds its Tools one by one
// with pick and runs them with call, unless the ToolSet is installed active.
// Resolution must be deterministic, and a failure must not partially register
// the returned collection: a ToolSet whose Tools fails, or that returns one bad
// Tool (see Tool), is unavailable as a whole. A Tool's ID in the Session is
// "<set>.<tool>".
type ToolSet interface {
	Spec() ToolSetSpec
	Tools(ctx context.Context) ([]Tool, error)
}

// ToolSetSpec identifies a ToolSet. The name must be stable and unique.
type ToolSetSpec struct {
	Name        string            `json:"name"`
	Description string            `json:"description,omitempty"`
	Metadata    map[string]string `json:"metadata,omitempty"`
}
