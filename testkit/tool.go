package testkit

import (
	"context"
	"slices"
	"sync"

	"github.com/jinhuang712/gotato/core"
)

// FakeTool returns a fixed result (or error) and records every ToolUse.
type FakeTool struct {
	mu   sync.Mutex
	spec core.ToolSpec
	// Result is returned on each call. Err, when set, is returned instead.
	Result core.ToolResult
	Err    error
	// Handler, when set, computes the result per call and overrides Result.
	Handler func(context.Context, core.ToolUse) (core.ToolResult, error)
	uses    []core.ToolUse
}

// NewFakeTool creates a FakeTool with an object schema that accepts any
// properties and returns text.
func NewFakeTool(id, text string) *FakeTool {
	return &FakeTool{
		spec:   core.ToolSpec{ID: id, Name: id, Description: "fake tool " + id, InputSchema: []byte(`{"type":"object"}`)},
		Result: core.ToolResult{Status: core.ToolResultStatusOK, Content: []core.ContentPart{{Kind: core.ContentKindText, Text: text}}},
	}
}

// Spec implements core.Tool.
func (t *FakeTool) Spec() core.ToolSpec { return t.spec }

// Execute implements core.Tool.
func (t *FakeTool) Execute(ctx context.Context, use core.ToolUse, _ core.ToolProgressFunc) (core.ToolResult, error) {
	t.mu.Lock()
	t.uses = append(t.uses, use)
	handler, err, result := t.Handler, t.Err, t.Result
	t.mu.Unlock()
	if handler != nil {
		return handler(ctx, use)
	}
	if err != nil {
		return core.ToolResult{}, err
	}
	return result.Clone(), nil
}

// Uses returns the recorded ToolUses, deep-copied so a caller cannot mutate
// the recording the fake keeps.
func (t *FakeTool) Uses() []core.ToolUse {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]core.ToolUse, len(t.uses))
	for i, use := range t.uses {
		out[i] = cloneToolUse(use)
	}
	return out
}

func cloneToolUse(use core.ToolUse) core.ToolUse {
	out := use
	out.Arguments = slices.Clone(use.Arguments)
	return out
}

// Calls returns how many times Execute ran.
func (t *FakeTool) Calls() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.uses)
}

// FakeTool implements this Extension, which the compiler checks here.
var _ core.Tool = (*FakeTool)(nil)
