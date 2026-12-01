package core

import "context"

// This file holds the package's Extensions: the interfaces a team implements to
// extend Gotato, with the values they are given (decision 058).
// gotato/extensions_test.go fails when an exported interface or function type
// is declared in another file and is not listed there with a reason.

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
	Stream(context.Context, ModelRequest) (ModelStream, error)
	Config() ModelConfig
}

// ModelStream is the events of one model call. One goroutine reads it: Recv
// returns the next event, and io.EOF after the last. The caller always calls
// Close, which releases the call.
type ModelStream interface {
	Recv(context.Context) (ModelEvent, error)
	Close() error
}
