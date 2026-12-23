package core

import (
	"github.com/jinhuang712/gotato/models"
)

// The Stage of an ExtensionFailed that no Extension's failure published: the
// ToolSet it names after toolSetStage did not resolve, or a ToolSource failed.
const (
	toolSetStage    = "toolset:"
	toolSourceStage = "toolsource"
)

// prepareToolSets resolves the ToolSets at the start of the Run. The first Run
// uses NewSession's resolution when there is one. A ToolSet that fails is
// skipped with an ExtensionFailed Event.
func (r *run) prepareToolSets() *models.RuntimeError {
	tools := r.s.tools
	if len(tools.sets) == 0 {
		return nil
	}
	got := tools.got
	if !tools.fresh {
		// [LIVENESS] a slow ToolSet cannot delay the delivery of RunStarted, so it is written first.
		if failure := r.flush(); failure != nil {
			return failure
		}
		var failure *models.RuntimeError
		if got, failure = tools.askSets(r.ctx, got); failure != nil {
			return failure
		}
	}
	tools.fresh = false
	if failure := tools.show(got); failure != nil {
		return failure
	}
	for _, name := range tools.view.Load().unavailable() {
		r.s.stage(ExtensionFailed{Header: r.header(), Stage: toolSetStage + name, Code: models.CodeToolResolutionFailure})
	}
	return nil
}

// refreshTools reads every ToolSource again before a model call, and asks the
// filter. A ToolSource that fails leaves the last view in place and stores an
// ExtensionFailed Event, as a failing ToolSet does. Only a ctx that ended, or a
// filter that failed, fails the Run.
func (r *run) refreshTools() *models.RuntimeError {
	tools := r.s.tools
	if !tools.hasSources() {
		return nil
	}
	got, failure := tools.askSources(r.ctx)
	if failure == nil {
		return tools.show(got)
	}
	if ended := contextFailure(r.ctx, "ToolSource"); ended != nil {
		return ended
	}
	r.s.stage(ExtensionFailed{Header: r.header(), Stage: toolSourceStage, Code: failure.Code})
	return nil
}
