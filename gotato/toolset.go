package gotato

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
// RuntimeError so a broken ToolSet fails NewSession instead of crashing the process.
// [LIVENESS] a ToolSet whose Spec panics fails NewSession, not the process.
func toolSetSpec(set models.ToolSet) (spec models.ToolSetSpec, err error) {
	if failure := callHost("ToolSet.Spec", func() error {
		spec = set.Spec()
		return nil
	}); failure != nil {
		return models.ToolSetSpec{}, runtimeError(models.CodeExtensionFailure, "ToolSet", PublicText(failure, "ToolSet.Spec failed"), failure)
	}
	return spec, nil
}

// resolveToolSet asks one ToolSet for its Tools and takes them in. Any
// failure, of the ToolSet or of one of its Tools, is the ToolSet's.
func resolveToolSet(ctx context.Context, state *toolSetState) ([]toolEntry, error) {
	var tools []models.Tool
	err := callHost("ToolSet", func() (failure error) {
		tools, failure = state.set.Tools(ctx)
		return failure
	})
	if err != nil {
		return nil, runtimeError(models.CodeToolResolutionFailure, "ToolSet", PublicText(err, "cannot resolve ToolSet "+state.spec.Name), err)
	}
	return intake("ToolSet "+state.spec.Name, tools, nil, nil)
}

// toolSetState tracks one installed ToolSet. Its Tools are resolved at
// NewSession and again at the start of every Run, never inside a Run, so the
// catalog is the same on every request of a Run.
type toolSetState struct {
	set      models.ToolSet
	spec     models.ToolSetSpec
	mode     installMode
	resolved []toolEntry
	// failure is why the last resolution failed; nil when the ToolSet is
	// available. An unavailable ToolSet holds no Tools.
	failure error
}
