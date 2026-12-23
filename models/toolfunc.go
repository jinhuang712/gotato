package models

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"sync"
)

// NewFuncTool exposes an ordinary Go function as a Tool. The input type must be
// a struct; its exported fields become the JSON Schema properties Core
// validates before the executor runs.
//
// Field rules follow encoding/json: the `json` tag renames a field, `-` skips
// it, and `omitempty` or `omitzero` marks it optional. A pointer field is
// optional too. The `description` tag documents a field, and the `enum` tag
// lists the allowed values of a string, comma separated. A type that decodes
// itself with an UnmarshalJSON of its own is refused, since nothing says what it
// takes.
//
// The returned Tool never sees provider objects: Core validates the arguments,
// unmarshals them into In, and turns a returned error into a failed Tool
// Result.
func NewFuncTool[In any, Out any](name, description string, fn func(context.Context, In) (Out, error)) (Tool, error) {
	if fn == nil {
		return nil, funcToolRefused("function is nil", nil)
	}
	return NewFuncToolWithProgress(name, description, func(ctx context.Context, in In, _ ToolProgressFunc) (Out, error) {
		return fn(ctx, in)
	})
}

// NewFuncToolWithProgress is NewFuncTool for a function that reports bounded
// progress while it runs.
func NewFuncToolWithProgress[In any, Out any](name, description string, fn func(context.Context, In, ToolProgressFunc) (Out, error)) (Tool, error) {
	if strings.TrimSpace(name) == "" {
		return nil, funcToolRefused("Tool name is empty", nil)
	}
	if fn == nil {
		return nil, funcToolRefused("function is nil", nil)
	}
	encoded, err := encodedSchemaFor(reflect.TypeFor[In]())
	if err != nil {
		return nil, funcToolRefused("cannot derive InputSchema for "+name+": "+err.Error(), err)
	}
	return &funcTool[In, Out]{
		spec: ToolSpec{ID: name, Name: name, Description: description, InputSchema: encoded},
		fn:   fn,
	}, nil
}

// funcToolRefused is the error of a function that cannot be made a Tool.
func funcToolRefused(message string, cause error) error {
	return runtimeError(CodeInvalidArgument, "NewFuncTool", message, cause)
}

// encodedSchemas holds the encoded InputSchema of each input type, by its
// reflect.Type, since a ToolSource may build its Tools again for every Turn.
// A Tool's spec is cloned on its way out, so none of them changes.
var encodedSchemas sync.Map

// encodedSchemaFor returns the JSON of the InputSchema of t.
func encodedSchemaFor(t reflect.Type) (json.RawMessage, error) {
	known, _ := encodedSchemas.Load(t)
	if encoded, ok := known.(json.RawMessage); ok {
		return encoded, nil
	}
	schema, err := inputSchemaFor(t)
	if err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(schema)
	if err != nil {
		return nil, err
	}
	encodedSchemas.Store(t, json.RawMessage(encoded))
	return encoded, nil
}

type funcTool[In any, Out any] struct {
	spec ToolSpec
	fn   func(context.Context, In, ToolProgressFunc) (Out, error)
}

func (t *funcTool[In, Out]) Spec() ToolSpec { return cloneToolSpec(t.spec) }

func (t *funcTool[In, Out]) Execute(ctx context.Context, use ToolUse, progress ToolProgressFunc) (ToolResult, error) {
	var input In
	if len(use.Arguments) > 0 {
		if err := json.Unmarshal(use.Arguments, &input); err != nil {
			return ToolResult{}, runtimeError(CodeToolArgumentFailure, "Tool", "cannot decode arguments for "+t.spec.ID, err)
		}
	}
	output, err := t.fn(ctx, input, progress)
	if err != nil {
		return ToolResult{}, err
	}
	return toolResultFor(output)
}

func toolResultFor(output any) (ToolResult, error) {
	switch typed := output.(type) {
	case ToolResult:
		return typed, nil
	case *ToolResult:
		if typed == nil {
			return ToolResult{Status: ToolResultStatusOK}, nil
		}
		return *typed, nil
	case string:
		return ToolResult{Status: ToolResultStatusOK, Content: []ContentPart{{Kind: ContentKindText, Text: typed}}}, nil
	case []ContentPart:
		return ToolResult{Status: ToolResultStatusOK, Content: cloneParts(typed)}, nil
	}
	encoded, err := json.Marshal(output)
	if err != nil {
		return ToolResult{}, runtimeError(CodeToolExecutionFailure, "Tool", "cannot encode Tool output", err)
	}
	return ToolResult{Status: ToolResultStatusOK, Content: []ContentPart{{Kind: ContentKindJSON, Text: string(encoded)}}}, nil
}

// ToolWithEffect returns tool with its spec's Effect set to effect. It suits
// tools built by NewFuncTool and tools from sources that leave Effect unset.
func ToolWithEffect(tool Tool, effect ToolEffect) Tool {
	return effectTool{Tool: tool, effect: effect}
}

type effectTool struct {
	Tool

	effect ToolEffect
}

func (t effectTool) Spec() ToolSpec {
	spec := t.Tool.Spec()
	spec.Effect = t.effect
	return spec
}
