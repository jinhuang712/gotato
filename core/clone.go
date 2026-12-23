package core

import (
	"maps"
	"slices"

	"github.com/jinhuang712/gotato/models"
)

// The copies here repeat the unexported ones of package models, which this
// package cannot reach; three more exported methods would cost a reader more.

func cloneMessages(messages []models.Message) []models.Message {
	out := make([]models.Message, len(messages))
	for i, message := range messages {
		out[i] = message.Clone()
	}
	return out
}

// cloneParts copies content as ToolResult.Clone copies a result's Content.
func cloneParts(content []models.ContentPart) []models.ContentPart {
	return models.ToolResult{Content: content}.Clone().Content
}

// cloneToolResultMetadata copies a Tool Result for a Message that holds its
// output in Parts.
func cloneToolResultMetadata(result models.ToolResult) *models.ToolResult {
	result.Content = nil
	clone := result.Clone()
	return &clone
}

func cloneToolSpec(spec models.ToolSpec) models.ToolSpec {
	out := spec
	out.InputSchema = slices.Clone(spec.InputSchema)
	out.OutputSchema = slices.Clone(spec.OutputSchema)
	out.Metadata = maps.Clone(spec.Metadata)
	return out
}

func cloneToolSpecs(specs []models.ToolSpec) []models.ToolSpec {
	out := make([]models.ToolSpec, len(specs))
	for i, spec := range specs {
		out[i] = cloneToolSpec(spec)
	}
	return out
}

// cloneToolCalls copies calls as Message.Clone copies a message's ToolCalls.
func cloneToolCalls(calls []models.ToolCall) []models.ToolCall {
	return models.Message{ToolCalls: calls}.Clone().ToolCalls
}
