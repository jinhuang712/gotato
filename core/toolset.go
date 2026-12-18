package core

import (
	"context"

	"github.com/jinhuang712/gotato/models"
)

// installMode says how much of a ToolSet the Model sees.
type installMode int

const (
	// modeListed: the catalog shows the ToolSet's description and all its
	// Tool names. The default.
	modeListed installMode = iota
	// modeFolded: the catalog shows the description and a count of Tools.
	modeFolded
	// modeActive: every Tool is visible, as if it were a base Tool.
	modeActive
)

type toolSetConfig struct {
	set  models.ToolSet
	mode installMode
}

// toolSetSpec reads a ToolSet's Spec, converting an application panic into a
// RuntimeError so a broken ToolSet fails construction or resolution.
// [LIVENESS] a ToolSet whose Spec panics cannot crash the process.
func toolSetSpec(set models.ToolSet) (spec models.ToolSetSpec, err error) {
	if failure := callHost("ToolSet.Spec", func() error {
		spec = set.Spec()
		return nil
	}); failure != nil {
		return models.ToolSetSpec{}, runtimeError(models.CodeExtensionFailure, "ToolSet", PublicText(failure, "ToolSet.Spec failed"), failure)
	}
	return spec, nil
}

// setResult is one ToolSet's answer to a resolution.
type setResult struct {
	state       *toolSetState
	tools       []toolEntry
	description string
	err         error
}

// setResolution holds a ToolSet and whether it still needs a description.
type setResolution struct {
	state           *toolSetState
	needDescription bool
}

// resolveToolSet asks one ToolSet for its Tools and takes them in. Any
// failure, of the ToolSet or of one of its Tools, is the ToolSet's.
func resolveToolSet(ctx context.Context, request setResolution) setResult {
	state := request.state
	var tools []models.Tool
	err := callHost("ToolSet", func() (failure error) {
		tools, failure = state.set.Tools(ctx)
		return failure
	})
	// [FAILURE-CLASS] a ToolSet that fails to list provides no Tools for this Run.
	if err != nil {
		return setResult{state: state, err: runtimeError(models.CodeToolResolutionFailure, "ToolSet", PublicText(err, "cannot resolve ToolSet "+state.spec.Name), err)}
	}
	entries, err := intake("ToolSet "+state.spec.Name, tools, nil, nil)
	// [CONTRACT] only a successfully resolved ToolSet can supply its description.
	if err != nil {
		return setResult{state: state, err: err}
	}
	result := setResult{state: state, tools: entries}
	if request.needDescription {
		spec, err := toolSetSpec(state.set)
		// [LIVENESS] a panic while reading the description leaves the ToolSet unavailable.
		if err != nil {
			return setResult{state: state, err: err}
		}
		result.description = spec.Description
	}
	return result
}

// toolSetState tracks one installed ToolSet. Its Tools are resolved before
// the first Model request of each Run so the catalog stays stable for that Run.
type toolSetState struct {
	set      models.ToolSet
	spec     models.ToolSetSpec
	mode     installMode
	resolved []toolEntry
	// failure is why the last resolution failed; nil when the ToolSet is
	// available. An unavailable ToolSet holds no Tools.
	failure error
}
