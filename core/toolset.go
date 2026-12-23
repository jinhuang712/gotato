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

// installedSet is a ToolSet as it was installed.
type installedSet struct {
	set  models.ToolSet
	name string
	mode installMode
}

// setAnswer is what a ToolSet answered when it was resolved last: its Tools, or
// why it is unavailable, and then it holds none. Its Tools are resolved before
// the first Model request of each Run, so the catalog stays stable for that Run.
type setAnswer struct {
	tools       []toolEntry
	description string
	failure     *models.RuntimeError
}

// resolve asks the ToolSet for its Tools and takes them in. Any failure, of the
// ToolSet or of one of its Tools, is the ToolSet's: it provides no Tools for
// this Run. description is the one it has given so far.
func (s *installedSet) resolve(ctx context.Context, description string) setAnswer {
	unavailable := func(failure *models.RuntimeError) setAnswer {
		return setAnswer{description: description, failure: failure}
	}
	var tools []models.Tool
	err := callHost("ToolSet", func() (failure error) {
		tools, failure = s.set.Tools(ctx)
		return failure
	})
	if err != nil {
		return unavailable(runtimeError(models.CodeToolResolutionFailure, "ToolSet", PublicText(err, "cannot resolve ToolSet "+s.name), err))
	}
	entries, failure := intake("ToolSet "+s.name, tools, nil, nil)
	if failure != nil {
		return unavailable(failure)
	}
	// [CONTRACT] the first description that is not empty is kept, so a refresh preserves the prompt prefix.
	if description == "" {
		spec, failure := toolSetSpec(s.set)
		if failure != nil {
			return unavailable(failure)
		}
		description = spec.Description
	}
	return setAnswer{tools: entries, description: description}
}

// toolSetSpec reads a ToolSet's Spec.
func toolSetSpec(set models.ToolSet) (models.ToolSetSpec, *models.RuntimeError) {
	var spec models.ToolSetSpec
	// [LIVENESS] a ToolSet whose Spec panics cannot crash the process.
	if err := callHost("ToolSet.Spec", func() error { spec = set.Spec(); return nil }); err != nil {
		return models.ToolSetSpec{}, runtimeError(models.CodeExtensionFailure, "ToolSet", PublicText(err, "ToolSet.Spec failed"), err)
	}
	return spec, nil
}
