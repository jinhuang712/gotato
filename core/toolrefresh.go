package core

import (
	"context"

	"github.com/jinhuang712/gotato/models"
)

// prepareToolSets flushes RunStarted before resolving deferred ToolSets and
// refreshes the Session's ToolSets for this Run.
// [LIVENESS] a slow ToolSet cannot delay delivery of RunStarted.
func (a *Session) prepareToolSets(ctx context.Context, header Header) *models.RuntimeError {
	if len(a.tools.registry.sets) > 0 && !a.tools.registry.fresh {
		if err := a.flush(ctx); err != nil {
			return err
		}
	}
	return a.refreshToolSets(ctx, header)
}

// refreshToolSets resolves the ToolSets at the start of a Run. The first Run
// reuses NewSession's resolution when available. A ToolSet that fails is
// skipped with an ExtensionFailed Event.
func (a *Session) refreshToolSets(ctx context.Context, header Header) *models.RuntimeError {
	if len(a.tools.registry.sets) == 0 {
		return nil
	}
	results, err := a.tools.registry.resolveAll(ctx)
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
		a.stage(ExtensionFailed{Header: header, Stage: "toolset:" + name, Code: models.CodeToolResolutionFailure})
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

// refreshToolsInRun is refreshTools for a Run: a ToolSource that fails leaves
// the last set in place and stores an ExtensionFailed Event, as a failing
// ToolSet does. Only a ctx that ended, or a filter that failed, fails the Run.
func (a *Session) refreshToolsInRun(ctx context.Context) *models.RuntimeError {
	sourceErr, filterErr := a.refreshTools(ctx)
	if filterErr != nil {
		return asRuntimeError(filterErr)
	}
	if sourceErr == nil {
		return nil
	}
	if failure := contextFailure(ctx, "ToolSource"); failure != nil {
		return failure
	}
	a.stage(ExtensionFailed{Header: a.runHeader(), Stage: "toolsource", Code: asRuntimeError(sourceErr).Code})
	return nil
}
