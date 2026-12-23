package core

import (
	"context"
	"slices"
	"sort"
	"sync"

	"github.com/jinhuang712/gotato/models"
)

// catalogTool is one Tool of an installed ToolSet under its qualified ID.
type catalogTool struct {
	id   string
	tool models.Tool
	// spec is the visible spec: the qualified ID, and a Name that is never empty.
	spec models.ToolSpec
	set  *toolSetState
}

// sessionTools is the Session's Tools: the registry of what is installed, and
// the lock the visibility of a Tool changes under. mu is the lock
// ToolInspector.Tools reads under, around the registry's own: the holder of the
// Session's admission token takes it only to swap in what it learned from the
// host, which cannot fail. It is held with no other lock of the Session, and no
// host call is made under it.
type sessionTools struct {
	mu       sync.Mutex
	registry *toolRegistry
}

// toolRegistry owns Tool identity and visibility for one Session: which Tools a
// request declares, and which the Model reaches with pick and call.
type toolRegistry struct {
	toolCatalog

	rootTools   []toolEntry
	sources     []ToolSource
	sourceTools []toolEntry
	// pickSources supply Tools behind call, and pickTools are what they
	// supplied last.
	pickSources []ToolSource
	pickTools   []toolEntry
	// byQualified are the declared Tools by every name they answer to, and
	// reached the Tools behind call by their qualified IDs.
	byQualified map[string]toolEntry
	reached     map[string]toolEntry
	specs       []models.ToolSpec
	// fresh is true until the first Run: NewSession just resolved every
	// ToolSet, so that Run does not resolve them again.
	fresh    bool
	pick     *pickTool
	searcher ToolSearcher
	// mu guards specs, byQualified and reached, and the sets and kept of the
	// embedded toolCatalog. The only updater
	// is the holder of the Session's admission token: it asks the host
	// (ToolSources, ToolSets, the filter) with no lock held, takes in what it
	// learned through intake, where every check lives, and takes the locks
	// only to swap it in, which cannot fail. It holds the Session's
	// tools lock (sessionTools.mu), the lock ToolInspector.Tools reads under,
	// around mu, the inner lock. Every reader on another goroutine, such as pick,
	// takes mu.
	mu sync.Mutex
}

func newToolRegistry(ctx context.Context, cfg *sessionConfig) (*toolRegistry, error) {
	registry := &toolRegistry{
		maxEffect:   cfg.maxEffect,
		filter:      cfg.toolFilter,
		byCatalog:   map[string]*catalogTool{},
		sources:     cfg.toolSources,
		pickSources: cfg.pickSources,
		searcher:    cfg.toolSearcher,
	}
	if registry.searcher == nil {
		registry.searcher = bm25Searcher{}
	}
	registry.pick = &pickTool{registry: registry}
	var err error
	if registry.sets, err = installedToolSets(cfg.toolSets); err != nil {
		return nil, err
	}
	// The root surface is taken in once the ToolSets are named, so it cannot
	// take one of their names.
	if registry.rootTools, err = intake("WithTools", cfg.tools, nil, registry.rootName); err != nil {
		return nil, err
	}
	supplied, err := registry.collectSources(ctx)
	if err != nil {
		return nil, err
	}
	registry.sourceTools, registry.pickTools = supplied.declared, supplied.reached
	if err = initToolSets(ctx, registry, cfg); err != nil {
		return nil, err
	}
	registry.rebuild()
	return registry, nil
}

// initToolSets resolves installed ToolSets immediately or defers resolution
// to the first Run while still screening static catalog names.
func initToolSets(ctx context.Context, r *toolRegistry, cfg *sessionConfig) error {
	var err error
	if cfg.deferToolSets {
		r.kept, err = r.screen(r.catalogIDs(nil))
		return err
	}
	results, err := r.resolveAll(ctx)
	if err != nil {
		return err
	}
	if r.kept, err = r.screen(r.catalogIDs(results)); err != nil {
		return err
	}
	r.install(results)
	r.fresh = true
	return nil
}

// resolveAll asks every installed ToolSet for its Tools. A ToolSet that fails
// is reported in its result, never as an error; only a context that ended
// fails the call, so a canceled caller gets no half-resolved Session. After
// NewSession's own resolution it returns nil for the first Run, which uses
// that answer. It resolves the ToolSets concurrently without holding mu
// during calls into a ToolSet, which may be slow.
func (r *toolRegistry) resolveAll(ctx context.Context) ([]setResult, error) {
	if r.fresh {
		r.fresh = false
		return nil, nil
	}
	pending := make([]setResolution, len(r.sets))
	// [CONCURRENCY] snapshot the descriptions under the same lock as ToolSets and install.
	r.mu.Lock()
	for i, state := range r.sets {
		pending[i] = setResolution{state: state, needDescription: state.spec.Description == ""}
	}
	r.mu.Unlock()

	// Every ToolSet resolves at once, so a Run waits for the slowest ToolSet,
	// not the sum. Each answer lands in its own slot, in install order, so the
	// catalog bytes never depend on which ToolSet answered first.
	results := make([]setResult, len(pending))
	var wg sync.WaitGroup
	for i, request := range pending {
		wg.Go(func() {
			results[i] = resolveToolSet(ctx, request)
		})
	}
	wg.Wait()
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, runtimeError(codeForContext(ctxErr), "ToolSet", "context ended while resolving ToolSets", ctxErr)
	}
	return results, nil
}

// apply installs a resolution (nil results keep the catalog as it is) and the
// filter's answer kept for it, and returns the names of the ToolSets that are
// unavailable now.
func (r *toolRegistry) apply(results []setResult, kept map[string]bool) (unavailable []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.kept = kept
	if results != nil {
		r.install(results)
	}
	r.rebuild()
	return r.unavailableNames()
}

// cappedEffect reports whether a Tool carries the qualified ID id and the
// Effect cap hides it, and the Effect it declares. A Tool the filter refuses is
// not reported: the filter is how a Session keeps a Tool's existence quiet.
func (r *toolRegistry) cappedEffect(id string) (models.ToolEffect, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, entry := range slices.Concat(r.staticTools(), r.pickTools) {
		if entry.spec.ID == id && r.hidden(entry.spec) {
			return entry.spec.Effect, true
		}
	}
	if entry, ok := r.byCatalog[id]; ok && r.hidden(entry.spec) {
		return entry.spec.Effect, true
	}
	return models.ToolEffectUnspecified, false
}

// visibleTools is the visible Tool set as rebuild gathers it.
type visibleTools struct {
	byQualified map[string]toolEntry
	specs       []models.ToolSpec
}

// add makes a Tool visible under its qualified ID, with a Name that is never empty.
func (v *visibleTools) add(qualified string, tool models.Tool, spec models.ToolSpec) {
	visible := cloneToolSpec(spec)
	visible.ID = qualified
	if visible.Name == "" {
		visible.Name = spec.ID
	}
	v.byQualified[qualified] = toolEntry{tool: tool, spec: visible}
	v.specs = append(v.specs, visible)
}

func (v *visibleTools) addEntries(entries []toolEntry, hidden func(models.ToolSpec) bool) {
	for _, entry := range entries {
		if !hidden(entry.spec) {
			v.add(entry.spec.ID, entry.tool, entry.spec)
		}
	}
}

func (v *visibleTools) addActive(catalog []catalogTool, visible func(*catalogTool) bool) {
	for i := range catalog {
		if entry := &catalog[i]; entry.set.mode == modeActive && visible(entry) {
			v.add(entry.id, entry.tool, entry.spec)
		}
	}
}

// rebuild recomputes the Tools a request declares and those behind call. The
// fixed base Tools (WithTools, active ToolSets, and pick and call) sort by
// qualified ID at the front, and the Tools of the ToolSources follow in source
// order. A Tool above the Effect cap is left out entirely, so it is neither
// offered nor resolvable by any name. It cannot fail: intake checked every Tool,
// and no two of them share an ID (rootName, install).
func (r *toolRegistry) rebuild() {
	visible := visibleTools{byQualified: map[string]toolEntry{}, specs: make([]models.ToolSpec, 0, len(r.rootTools))}
	visible.addEntries(r.rootTools, r.hidden)
	visible.addActive(r.catalog, r.catalogVisible)
	if r.reaches() {
		r.pick.description = r.catalogText()
		visible.add(models.PickToolName, r.pick, r.pick.Spec())
		visible.add(models.CallToolName, throughTool{}, throughTool{}.Spec())
	}
	sort.Slice(visible.specs, func(i, j int) bool { return visible.specs[i].ID < visible.specs[j].ID })
	visible.addEntries(r.sourceTools, r.hidden)
	r.byQualified = visible.byQualified
	r.specs = visible.specs
	r.reached = r.behindCall()
	r.aliasStatic()
}

// reaches reports whether the Session has anything behind call: a ToolSet that
// is not active, or a source of WithPickSource. pick and call stay while it
// does, even when none of it is available or allowed now, so the Tool list
// stays the same.
func (r *toolRegistry) reaches() bool {
	return len(r.pickSources) > 0 || slices.ContainsFunc(r.sets, func(state *toolSetState) bool { return state.mode != modeActive })
}

// behindCall gathers the Tools the Model reaches with pick and call: those the
// Effect cap and the filter let through.
func (r *toolRegistry) behindCall() map[string]toolEntry {
	reached := map[string]toolEntry{}
	for i := range r.catalog {
		if entry := &r.catalog[i]; entry.set.mode != modeActive && r.indexable(entry) {
			reached[entry.id] = toolEntry{tool: entry.tool, spec: entry.spec}
		}
	}
	for _, entry := range r.pickTools {
		if !r.hidden(entry.spec) {
			reached[entry.spec.ID] = entry
		}
	}
	return reached
}

// reachedSpecs lists the specs of the Tools behind call in ID order. The caller
// holds mu.
func (r *toolRegistry) reachedSpecs() []models.ToolSpec {
	specs := make([]models.ToolSpec, 0, len(r.reached))
	for _, entry := range r.reached {
		specs = append(specs, entry.spec)
	}
	sort.Slice(specs, func(i, j int) bool { return specs[i].ID < specs[j].ID })
	return specs
}

// aliasStatic lets the ID and the Name of every visible static Tool resolve
// too, where no Tool the Model can call has them as its ID.
func (r *toolRegistry) aliasStatic() {
	// A local Tool name stays reachable when it is unambiguous, so a Model
	// that answers with the bare name still resolves.
	for _, entry := range r.staticTools() {
		if r.hidden(entry.spec) {
			continue
		}
		for _, alias := range []string{entry.spec.ID, entry.spec.Name} {
			r.alias(alias, entry)
		}
	}
}

// alias lets name resolve to entry, unless name is empty or taken.
func (r *toolRegistry) alias(name string, entry toolEntry) {
	_, declared := r.byQualified[name]
	// [CONTRACT] the ID of a Tool behind call names that Tool: a declared one with the same Name does not take its calls.
	_, reached := r.reached[name]
	if name != "" && !declared && !reached {
		r.byQualified[name] = entry
	}
}

// staticTools is the root surface: Tools installed with WithTools(s) followed
// by the current Tools of every ToolSource.
func (r *toolRegistry) staticTools() []toolEntry {
	if len(r.sourceTools) == 0 {
		return r.rootTools
	}
	return slices.Concat(r.rootTools, r.sourceTools)
}

// lookup returns the Tool the Model calls by id, with its Spec: one the request
// declares, or one behind call. A model that calls the second by its own name,
// and not through call, is understood too.
func (r *toolRegistry) lookup(id string) (entry toolEntry, ok bool) {
	if entry, ok = r.byQualified[id]; !ok {
		entry, ok = r.reached[id]
	}
	return entry, ok
}

// throughCall reports whether the Model runs the Tool id through call: it is
// behind call, and the request does not declare it.
func (r *toolRegistry) throughCall(id string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, declared := r.byQualified[id]
	_, reached := r.reached[id]
	return reached && !declared
}

func (r *toolRegistry) visibleSpecs() []models.ToolSpec { return cloneToolSpecs(r.specs) }

// unavailableSet names the installed ToolSet that is unavailable now and whose
// namespace holds id, or returns "". A ToolSet's name holds no dot, and no
// root Tool takes a name in its namespace (rootName), so the prefix names one
// ToolSet.
func (r *toolRegistry) unavailableSet(id string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.unavailableSetLocked(id)
}

// toolSetStatus reports every installed ToolSet and its Tools for ToolSets.
func (r *toolRegistry) toolSetStatus() []ToolSetStatus {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]ToolSetStatus, 0, len(r.sets))
	for _, state := range r.sets {
		out = append(out, r.setStatus(state))
	}
	return out
}
