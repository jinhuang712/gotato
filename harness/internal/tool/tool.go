// Package tool holds what the harness's own tools are built from: a spec, the
// reading of a call's arguments, and a result of one text.
package tool

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/jinhuang712/gotato/models"
)

// Spec returns the spec of the tool id, whose schema is that of Args. The
// caller changes neither the spec nor its schema once a tool hands it out.
func Spec[Args any](id, description string, effect models.ToolEffect) models.ToolSpec {
	derived, err := models.NewFuncTool(id, description, func(context.Context, Args) (string, error) { return "", nil })
	// [IMPORTANT] the struct is fixed in the code, so a schema that cannot be built is a mistake in it and not a failure of a run.
	if err != nil {
		panic(fmt.Sprintf("tool: build the spec of %s: %v", id, err))
	}
	spec := derived.Spec()
	spec.Effect = effect
	return spec
}

// Sequential is spec for a tool whose calls run one at a time.
func Sequential(spec models.ToolSpec) models.ToolSpec {
	spec.Sequential = true
	return spec
}

// Decode reads the arguments of use into args, and returns what to tell the
// model when they are not valid, or "".
func Decode(use models.ToolUse, args any) (failure string) {
	// [FAILURE-CLASS] arguments the runtime let through but that do not decode go back to the model.
	if err := json.Unmarshal(use.Arguments, args); err != nil {
		return "The arguments are not valid: " + err.Error() + "."
	}
	return ""
}

// OK is the result of a call that did what was asked, with text and meta, which
// may be nil.
func OK(text string, meta map[string]string) models.ToolResult {
	return result(models.ToolResultStatusOK, text, meta)
}

// Failed is the result of a call that did not, with text that says why and what
// to do next.
func Failed(text string, meta map[string]string) models.ToolResult {
	return result(models.ToolResultStatusFailed, text, meta)
}

func result(status models.ToolResultStatus, text string, meta map[string]string) models.ToolResult {
	return models.ToolResult{
		Status:   status,
		Content:  []models.ContentPart{{Kind: models.ContentKindText, Text: text}},
		Metadata: meta,
	}
}
