package gotato

import (
	"maps"
	"slices"

	"github.com/jinhuang712/gotato/core"
)

func cloneMessages(messages []core.Message) []core.Message {
	out := make([]core.Message, len(messages))
	for i, message := range messages {
		out[i] = message.Clone()
	}
	return out
}

// cloneParts copies content as ToolResult.Clone copies a result's Content.
func cloneParts(content []core.ContentPart) []core.ContentPart {
	return core.ToolResult{Content: content}.Clone().Content
}

func cloneToolResultPtr(result core.ToolResult) *core.ToolResult {
	clone := result.Clone()
	return &clone
}

func cloneToolSpec(spec core.ToolSpec) core.ToolSpec {
	out := spec
	out.InputSchema = slices.Clone(spec.InputSchema)
	out.OutputSchema = slices.Clone(spec.OutputSchema)
	out.Metadata = maps.Clone(spec.Metadata)
	return out
}

func cloneToolSpecs(specs []core.ToolSpec) []core.ToolSpec {
	out := make([]core.ToolSpec, len(specs))
	for i, spec := range specs {
		out[i] = cloneToolSpec(spec)
	}
	return out
}

// cloneToolCalls copies calls as Message.Clone copies a message's ToolCalls.
func cloneToolCalls(calls []core.ToolCall) []core.ToolCall {
	return core.Message{ToolCalls: calls}.Clone().ToolCalls
}
