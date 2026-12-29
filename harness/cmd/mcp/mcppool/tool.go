package mcppool

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/jinhuang712/gotato/adapters/mcp"
	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

// tool is one tool of a server, as a listing of set gave it. A call counts as
// one in flight, so the server does not stop under it.
type tool struct {
	models.Tool

	server *server
	set    *mcp.ToolSet
}

// Execute implements models.Tool.
func (t *tool) Execute(ctx context.Context, use models.ToolUse, progress models.ToolProgressFunc) (models.ToolResult, error) {
	set, err := t.server.begin()
	if err != nil {
		return models.ToolResult{}, err
	}
	defer t.server.end()
	// [SECURITY] a server that stopped and started may have another tool under this name, which nobody allowed. One a Run holds does not stop.
	if set != t.set {
		return models.ToolResult{}, t.server.named("the server stopped since the tool " + t.Spec().ID + " was listed")
	}
	limit := t.server.pool.callIdle
	callCtx, stop, touch := withIdleTimeout(ctx, limit)
	defer stop()
	wrapped := progress
	if limit > 0 {
		wrapped = func(p string) {
			touch()
			if progress != nil {
				progress(p)
			}
		}
	}
	res, err := t.Tool.Execute(callCtx, use, wrapped)
	if err != nil && ctx.Err() == nil && errors.Is(context.Cause(callCtx), context.DeadlineExceeded) {
		return models.ToolResult{}, toolTimeoutError{
			text: fmt.Sprintf("mcp %s.%s: no response for %s, so the call timed out and may have run", t.server.def.Name, t.Spec().ID, limit),
		}
	}
	return res, err
}

// toolTimeoutError reports an idle MCP tool timeout with a model-safe message
// while unwrapping to context.DeadlineExceeded for failure classification.
type toolTimeoutError struct{ text string }

var _ core.PublicError = toolTimeoutError{}

func (e toolTimeoutError) Error() string  { return e.text }
func (e toolTimeoutError) Public() string { return e.text }
func (e toolTimeoutError) Unwrap() error  { return context.DeadlineExceeded }

// withIdleTimeout cancels the returned context with context.DeadlineExceeded
// if touch is not called within limit.
func withIdleTimeout(parent context.Context, limit time.Duration) (ctx context.Context, stop, touch func()) {
	if limit <= 0 {
		return parent, func() {}, func() {}
	}
	callCtx, cancel := context.WithCancelCause(parent)
	var mu sync.Mutex
	closed := false
	timer := time.AfterFunc(limit, func() { cancel(context.DeadlineExceeded) })
	stop = func() {
		mu.Lock()
		closed = true
		timer.Stop()
		mu.Unlock()
		cancel(nil)
	}
	touch = func() {
		mu.Lock()
		if !closed {
			timer.Reset(limit)
		}
		mu.Unlock()
	}
	return callCtx, stop, touch
}
