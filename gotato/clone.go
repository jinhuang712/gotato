package gotato

import (
	"maps"
	"slices"
)

func cloneMessages(messages []Message) []Message {
	out := make([]Message, len(messages))
	for i, message := range messages {
		out[i] = message.Clone()
	}
	return out
}

// cloneParts copies content as ToolResult.Clone copies a result's Content.
func cloneParts(content []ContentPart) []ContentPart {
	return ToolResult{Content: content}.Clone().Content
}

func cloneToolResultPtr(result ToolResult) *ToolResult { clone := result.Clone(); return &clone }

func cloneToolSpec(spec ToolSpec) ToolSpec {
	out := spec
	out.InputSchema = slices.Clone(spec.InputSchema)
	out.OutputSchema = slices.Clone(spec.OutputSchema)
	out.Metadata = maps.Clone(spec.Metadata)
	return out
}

func cloneToolSpecs(specs []ToolSpec) []ToolSpec {
	out := make([]ToolSpec, len(specs))
	for i, spec := range specs {
		out[i] = cloneToolSpec(spec)
	}
	return out
}

// cloneToolCalls copies calls as Message.Clone copies a message's ToolCalls.
func cloneToolCalls(calls []ToolCall) []ToolCall {
	return Message{ToolCalls: calls}.Clone().ToolCalls
}
