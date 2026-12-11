package core

import (
	"context"

	"github.com/jinhuang712/gotato/models"
)

// syncLoadedTools sets the loaded Tools to the ones a rewritten Transcript
// lists, so the Session offers the Tools a load would: a compaction unloads
// the Tools its Segment and kept tail did not call. A Tool of a ToolSet the
// Agent installed active is never loaded or unloaded.
func (a *Session) syncLoadedTools() error {
	caps, failure := a.history.capabilities()
	if failure != nil {
		return failure
	}
	if caps.Loaded == nil {
		return nil
	}
	recorded, err := loadedTools(caps.Loaded)
	if err != nil {
		return err
	}
	a.tools.mu.Lock()
	defer a.tools.mu.Unlock()
	a.tools.registry.syncLoaded(recorded)
	return nil
}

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
// skipped with an ExtensionFailed Event. A loaded Tool its ToolSet no longer
// carries is unloaded with a stored tool_unloaded Event (why: gone), which the
// Record folds, so every instance that loads the Record offers the same Tools.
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
	var recorded *[]string
	caps, failure := a.history.capabilities()
	if failure != nil {
		return failure
	}
	if source := caps.Loaded; source != nil {
		ids, err := loadedTools(source)
		if err != nil {
			return asRuntimeError(err)
		}
		recorded = &ids
	}
	a.tools.mu.Lock()
	report := a.tools.registry.apply(results, kept, recorded)
	a.tools.mu.Unlock()
	for _, name := range report.unavailable {
		a.stage(ExtensionFailed{Header: header, Stage: "toolset:" + name, Code: models.CodeToolResolutionFailure})
	}
	for _, id := range report.gone {
		a.stage(ToolUnloaded{Header: header, ToolID: id, Why: ToolUnloadedWhyGone})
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
	entries, err := a.tools.registry.collectSources(ctx)
	if err != nil {
		return err, nil
	}
	kept, err := a.tools.registry.screen(a.tools.registry.catalogIDs(nil))
	if err != nil {
		return nil, err
	}
	a.tools.mu.Lock()
	defer a.tools.mu.Unlock()
	a.tools.registry.refreshSources(entries, kept)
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
