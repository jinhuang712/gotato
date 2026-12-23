package core

import (
	"errors"

	"github.com/jinhuang712/gotato/models"
)

// toolEntry is a Tool as the registry holds it: with the Spec it read once,
// when the Tool entered (see intake).
type toolEntry struct {
	tool models.Tool
	spec models.ToolSpec
}

// intake is the one way a Tool enters the registry, whether it comes from
// WithTools, a ToolSource or a ToolSet. It reads each Tool's Spec once, checks
// it and keeps it, so nothing after intake calls Spec again or fails on a Tool.
// what names the source in an error. held are the Tools the source's IDs may
// not repeat, and check, when it is not nil, refuses the names a source may not
// take. A Tool that is nil, whose Spec panics or is invalid, or whose ID is
// taken fails the whole source: the caller never keeps part of it.
func intake(what string, tools []models.Tool, held []toolEntry, check func(models.ToolSpec) *models.RuntimeError) ([]toolEntry, *models.RuntimeError) {
	taken := make(map[string]bool, len(held)+len(tools))
	for _, entry := range held {
		taken[entry.spec.ID] = true
	}
	entries := make([]toolEntry, 0, len(tools))
	err := callHost("Tool.Spec", func() error {
		for _, tool := range tools {
			spec := cloneToolSpec(tool.Spec())
			if failure := admitSpec(what, spec, taken, check); failure != nil {
				return failure
			}
			taken[spec.ID] = true
			entries = append(entries, toolEntry{tool: tool, spec: spec})
		}
		return nil
	})
	// [LIVENESS] a nil Tool, or a Spec that panics, fails its source instead of the process.
	if panicked, ok := errors.AsType[*panicError](err); ok {
		return nil, runtimeError(models.CodeInvalidArgument, what, panicked.Public(), err)
	}
	if err != nil {
		return nil, asRuntimeError(err)
	}
	return entries, nil
}

// admitSpec checks the Spec of a Tool that enters from what: it is valid,
// check allows it, and its ID is not taken.
func admitSpec(what string, spec models.ToolSpec, taken map[string]bool, check func(models.ToolSpec) *models.RuntimeError) *models.RuntimeError {
	if err := validateToolSpec(spec); err != nil {
		return err
	}
	if check != nil {
		if err := check(spec); err != nil {
			return err
		}
	}
	// [CONTRACT] a Tool ID names one Tool of the root namespace, or of its ToolSet.
	if taken[spec.ID] {
		return runtimeError(models.CodeInvalidArgument, what, what+" has a duplicate Tool ID: "+spec.ID, nil)
	}
	return nil
}
