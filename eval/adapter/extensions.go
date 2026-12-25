// Package adapter runs an agent on a task's prompts and turns what it printed into
// a trace. There is one adapter per agent; each runs its agent as a child
// process in the trial's workspace, so wall time and peak memory are read
// the same way for every agent. Gotato uses the harness through the gotato CLI.
package adapter

import (
	"context"
	"time"

	"github.com/jinhuang712/gotato/eval/trace"
)

// Adapter runs one agent.
type Adapter interface {
	// Name is the agent's name, as a trace's Env records it.
	Name() string
	// Run sends job's prompts in order to one conversation of the agent in
	// job.Dir, each once the agent finished the one before, and waits until
	// it ends or job.Limit passes, when it stops the agent. It writes the
	// agent's raw output under job.OutDir and returns it with its trace. An
	// agent that ran and failed is a trace that says so, not an error; an
	// error is an agent that could not be run or read, or ctx's own when it
	// ended before the agent did.
	Run(ctx context.Context, job Job) (Result, error)
}

// Job is one conversation for an agent.
type Job struct {
	// Prompts are sent in order to one conversation.
	Prompts []string
	// Dir is the workspace the agent runs in.
	Dir string
	// OutDir is the folder the agent's raw output is written to.
	OutDir string
	// Model is a "<provider>/<model>", and Effort the model's effort; empty
	// is the agent's default.
	Model  string
	Effort string
	// Limit is the time the agent may take, without what the provider has it
	// wait before it takes a request.
	Limit time.Duration
	// SoftCeilingTokens is the size past which the conversation compacts
	// when a Run ends; 0 keeps the agent's own. It needs a Model.
	SoftCeilingTokens int
	// MCPConfig is the optional mcp.json written into the trial's home, if non-empty.
	MCPConfig []byte
}

// Result is what one Job left.
type Result struct {
	// Trace is what the agent did. Its Env is the caller's to fill.
	Trace trace.Trace
	// Stderr is what the agent wrote to its standard error, which says why one
	// that did nothing did not start.
	Stderr string
}
