package models

import (
	"maps"
	"slices"
)

func cloneParts(content []ContentPart) []ContentPart {
	out := slices.Clone(content)
	for i, part := range content {
		out[i].Data = slices.Clone(part.Data)
		out[i].Signature = slices.Clone(part.Signature)
		out[i].Metadata = maps.Clone(part.Metadata)
	}
	return out
}

func cloneToolCall(call ToolCall) ToolCall {
	call.Arguments = slices.Clone(call.Arguments)
	call.Signature = slices.Clone(call.Signature)
	return call
}

func cloneToolCalls(calls []ToolCall) []ToolCall {
	out := slices.Clone(calls)
	for i, call := range out {
		out[i] = cloneToolCall(call)
	}
	return out
}

func cloneToolSpec(spec ToolSpec) ToolSpec {
	out := spec
	out.InputSchema = slices.Clone(spec.InputSchema)
	out.OutputSchema = slices.Clone(spec.OutputSchema)
	out.Metadata = maps.Clone(spec.Metadata)
	return out
}
