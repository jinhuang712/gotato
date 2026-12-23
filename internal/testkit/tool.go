package testkit

import (
	"context"
	"slices"
	"sync"

	"github.com/jinhuang712/gotato/models"
)

// FakeTool returns a fixed result (or error) and records every ToolUse.
type FakeTool struct {
	mu   sync.Mutex
	spec models.ToolSpec
	// Result is returned on each call. Err, when set, is returned instead.
	Result models.ToolResult
	Err    error
	// Handler, when set, computes the result per call and overrides Result.
	Handler func(context.Context, models.ToolUse) (models.ToolResult, error)
	uses    []models.ToolUse
}

// NewFakeTool creates a FakeTool with an object schema that accepts any
// properties and returns text.
func NewFakeTool(id, text string) *FakeTool {
	return &FakeTool{
		spec:   models.ToolSpec{ID: id, Name: id, Description: "fake tool " + id, InputSchema: []byte(`{"type":"object"}`)},
		Result: models.ToolResult{Status: models.ToolResultStatusOK, Content: []models.ContentPart{{Kind: models.ContentKindText, Text: text}}},
	}
}

// Spec implements models.Tool.
func (t *FakeTool) Spec() models.ToolSpec { return t.spec }

// Execute implements models.Tool.
func (t *FakeTool) Execute(ctx context.Context, use models.ToolUse, _ models.ToolProgressFunc) (models.ToolResult, error) {
	t.mu.Lock()
	t.uses = append(t.uses, cloneToolUse(use))
	handler, err, result := t.Handler, t.Err, t.Result
	t.mu.Unlock()
	if handler != nil {
		return handler(ctx, use)
	}
	if err != nil {
		return models.ToolResult{}, err
	}
	return result.Clone(), nil
}

// Uses returns the recorded ToolUses. They are copied on the way in and on the
// way out, so nobody can change the recording the fake keeps.
func (t *FakeTool) Uses() []models.ToolUse {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]models.ToolUse, len(t.uses))
	for i, use := range t.uses {
		out[i] = cloneToolUse(use)
	}
	return out
}

func cloneToolUse(use models.ToolUse) models.ToolUse {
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
var _ models.Tool = (*FakeTool)(nil)

// MustTool builds a Tool from a function, as models.NewFuncTool does, with the
// Effect given. It panics when the function's types have no schema, which is a
// slip in the test's own code.
func MustTool[In, Out any](id, description string, effect models.ToolEffect, run func(context.Context, In) (Out, error)) models.Tool {
	tool, err := models.NewFuncTool(id, description, run)
	if err != nil {
		panic("testkit: " + err.Error())
	}
	return models.ToolWithEffect(tool, effect)
}
