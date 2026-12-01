package models

import (
	"maps"
	"slices"
)

func cloneParts(content []ContentPart) []ContentPart {
	out := make([]ContentPart, len(content))
	for i, part := range content {
		out[i] = part
		out[i].Data = slices.Clone(part.Data)
		out[i].Signature = slices.Clone(part.Signature)
		out[i].Metadata = maps.Clone(part.Metadata)
	}
	return out
}

func cloneToolCalls(calls []ToolCall) []ToolCall {
	if calls == nil {
		return nil
	}
	out := make([]ToolCall, len(calls))
	for i, call := range calls {
		out[i] = call
		out[i].Arguments = append([]byte(nil), call.Arguments...)
		out[i].Signature = slices.Clone(call.Signature)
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
