package core

import (
	"context"

	"github.com/jinhuang712/gotato/models"
)

// prepareToolSets flushes RunStarted before resolving deferred ToolSets and
// refreshes the Session's ToolSets for this Run.
// [LIVENESS] a slow ToolSet cannot delay delivery of RunStarted.
func (r *run) prepareToolSets() *models.RuntimeError {
	if registry := r.s.tools.registry; len(registry.sets) > 0 && !registry.fresh {
		if err := r.flush(); err != nil {
			return err
		}
	}
	return r.refreshToolSets()
}

// refreshToolSets resolves the ToolSets at the start of a Run. The first Run
// reuses NewSession's resolution when available. A ToolSet that fails is
// skipped with an ExtensionFailed Event.
func (r *run) refreshToolSets() *models.RuntimeError {
	a := r.s
	if len(a.tools.registry.sets) == 0 {
		return nil
	}
	results, err := a.tools.registry.resolveAll(r.ctx)
	if err != nil {
		return asRuntimeError(err)
	}
	kept, err := a.tools.registry.screen(a.tools.registry.catalogIDs(results))
	if err != nil {
		return asRuntimeError(err)
	}
	a.tools.mu.Lock()
	unavailable := a.tools.registry.apply(results, kept)
	a.tools.mu.Unlock()
	for _, name := range unavailable {
		a.stage(ExtensionFailed{Header: r.header(), Stage: "toolset:" + name, Code: models.CodeToolResolutionFailure})
	}
	return nil
}

// refreshTools re-reads every ToolSource and asks the filter again, with no
// lock held, then swaps both in. Static Tools and ToolSets are untouched; only
// the dynamic part of the registry is rebuilt. sourceErr is a failure of the
// ToolSources, which leaves the last set in place; filterErr is a failure of
// the filter.
func (a *Session) refreshTools(ctx context.Context) (sourceErr, filterErr error) {
	if !a.tools.registry.hasSources() {
		return nil, nil
	}
	supplied, err := a.tools.registry.collectSources(ctx)
	if err != nil {
		return err, nil
	}
	kept, err := a.tools.registry.screen(a.tools.registry.catalogIDs(nil))
	if err != nil {
		return nil, err
	}
	a.tools.mu.Lock()
	defer a.tools.mu.Unlock()
	a.tools.registry.refreshSources(supplied, kept)
	return nil, nil
}

// refreshTools is Session.refreshTools for a Run: a ToolSource that fails leaves
// the last set in place and stores an ExtensionFailed Event, as a failing
// ToolSet does. Only a ctx that ended, or a filter that failed, fails the Run.
func (r *run) refreshTools() *models.RuntimeError {
	sourceErr, filterErr := r.s.refreshTools(r.ctx)
	if filterErr != nil {
		return asRuntimeError(filterErr)
	}
	if sourceErr == nil {
		return nil
	}
	if failure := contextFailure(r.ctx, "ToolSource"); failure != nil {
		return failure
	}
	r.s.stage(ExtensionFailed{Header: r.header(), Stage: "toolsource", Code: asRuntimeError(sourceErr).Code})
	return nil
}
