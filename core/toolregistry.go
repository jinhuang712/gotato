package core

import (
	"context"
	"maps"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/jinhuang712/gotato/models"
)

// toolRegistry asks the host for the Tools of a Session and keeps the view of
// them the Session shows. What was installed never changes; the rest of its work
// belongs to one updater at a time, the holder of the Session's admission token,
// which asks the host with nothing locked and then shows a new view.
type toolRegistry struct {
	root    []toolEntry // WithTools
	sources []ToolSource
	// pickSources supply Tools behind call.
	pickSources []ToolSource
	sets        []*installedSet
	filter      func(string) bool
	// maxEffect hides every Tool above it; ToolEffectUnspecified means no cap.
	maxEffect models.ToolEffect
	searcher  ToolSearcher

	// got is what the host supplied last. Only the updater reads or writes it.
	got hostTools
	// fresh is true until the first Run: NewSession just resolved every
	// ToolSet, so that Run does not resolve them again.
	fresh bool
	// schemas are what the arguments of the calls are checked against.
	schemas schemaCache
	// view is what every reader takes, from any goroutine.
	view atomic.Pointer[toolView]
}

// hostTools is what the host supplied for a view: the Tools of the ToolSources,
// declared or behind call, the answer of each ToolSet in install order, and
// what the filter said of each Tool of a ToolSet, by ID.
type hostTools struct {
	declared, reached []toolEntry
	sets              []setAnswer
	kept              map[string]bool
}

func newToolRegistry(ctx context.Context, cfg *sessionConfig) (*toolRegistry, error) {
	r := &toolRegistry{
		sources: cfg.toolSources, pickSources: cfg.pickSources,
		filter: cfg.toolFilter, maxEffect: cfg.maxEffect, searcher: cfg.toolSearcher,
		schemas: schemaCache{},
	}
	if r.searcher == nil {
		r.searcher = bm25Searcher{}
	}
	if err := r.installSets(cfg.toolSets); err != nil {
		return nil, err
	}
	// The root surface is taken in once the ToolSets are named, so it cannot
	// take one of their names.
	root, err := intake("WithTools", cfg.tools, nil, r.rootName)
	if err != nil {
		return nil, err
	}
	r.root = root
	got, failure := r.askSources(ctx)
	if failure != nil {
		return nil, failure
	}
	if !cfg.deferToolSets {
		if got, failure = r.askSets(ctx, got); failure != nil {
			return nil, failure
		}
		r.fresh = true
	}
	if failure := r.show(got); failure != nil {
		return nil, failure
	}
	return r, nil
}

// show asks the filter about got and shows the view that comes of it. When the
// filter fails, the last view stays.
func (r *toolRegistry) show(got hostTools) *models.RuntimeError {
	kept, failure := r.screen(got.sets)
	if failure != nil {
		return failure
	}
	got.kept = kept
	r.got = got
	view := r.buildView(got)
	// [LIVENESS] a ToolSource that keeps renaming its Tools does not grow the cache.
	maps.DeleteFunc(r.schemas, func(id string, _ decodedSchema) bool { _, held := view.names[id]; return !held })
	r.view.Store(view)
	return nil
}

// screen asks the WithToolFilter keep about the Tools of every ToolSet. A
// Session without a filter keeps every Tool, and screen returns nil.
func (r *toolRegistry) screen(answers []setAnswer) (map[string]bool, *models.RuntimeError) {
	if r.filter == nil {
		return nil, nil
	}
	kept := map[string]bool{}
	err := callHost("WithToolFilter", func() error {
		for i, set := range r.sets {
			for _, entry := range answers[i].tools {
				id := qualify(set.name, entry.spec.ID)
				kept[id] = r.filter(id)
			}
		}
		return nil
	})
	// [FAILURE-CLASS] a filter that panics fails the Run, loudly, rather than change the Tool surface unseen.
	if err != nil {
		return nil, runtimeError(models.CodeExtensionFailure, "WithToolFilter", PublicText(err, "WithToolFilter failed"), err)
	}
	return kept, nil
}

// askSets asks every installed ToolSet for its Tools and returns got with their
// answers. A ToolSet that fails says so in its answer, never as an error; only a
// ctx that ended fails the call, so a canceled caller gets no half-resolved
// Session.
func (r *toolRegistry) askSets(ctx context.Context, got hostTools) (hostTools, *models.RuntimeError) {
	// Every ToolSet resolves at once, so a Run waits for the slowest ToolSet,
	// not the sum. Each answer lands in its own slot, in install order, so the
	// catalog bytes never depend on which ToolSet answered first.
	answers := make([]setAnswer, len(r.sets))
	var wg sync.WaitGroup
	for i, set := range r.sets {
		wg.Go(func() { answers[i] = set.resolve(ctx, got.sets[i].description) })
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return got, runtimeError(codeForContext(err), "ToolSet", "context ended while resolving ToolSets", err)
	}
	got.sets = answers
	return got, nil
}

// hasSources reports whether anything may supply other Tools between Turns.
func (r *toolRegistry) hasSources() bool { return len(r.sources)+len(r.pickSources) > 0 }

// askSources asks every ToolSource for its Tools, takes them in, and returns
// what the host supplied with them. A failure, a panic or a bad Tool of any
// ToolSource fails them all together, as one source. It asks them concurrently:
// a ToolSource may be slow. The Tools keep the order of the ToolSources.
func (r *toolRegistry) askSources(ctx context.Context) (hostTools, *models.RuntimeError) {
	got := r.got
	sources := slices.Concat(r.sources, r.pickSources)
	supplied := make([][]models.Tool, len(sources))
	failures := make([]error, len(sources))
	var wg sync.WaitGroup
	for i, source := range sources {
		wg.Go(func() {
			failures[i] = callHost("ToolSource", func() (failure error) {
				supplied[i], failure = source.Tools(ctx)
				return failure
			})
		})
	}
	wg.Wait()
	for _, err := range failures {
		if err == nil {
			continue
		}
		if failure := contextFailure(ctx, "ToolSource"); failure != nil {
			return got, failure
		}
		return got, runtimeError(models.CodeToolResolutionFailure, "ToolSource", PublicText(err, "ToolSource failed"), err)
	}
	declared, failure := intake("ToolSource", slices.Concat(supplied[:len(r.sources)]...), r.root, r.rootName)
	if failure != nil {
		return got, failure
	}
	reached, failure := intake("WithPickSource", slices.Concat(supplied[len(r.sources):]...), slices.Concat(r.root, declared), r.rootName)
	if failure != nil {
		return got, failure
	}
	got.declared, got.reached = declared, reached
	return got, nil
}

// rootName refuses a name a Tool of the root surface (WithTools, a ToolSource)
// cannot take, by its ID or its Name: pick or call, or a name under the
// namespace of an installed ToolSet. A dotted name of your own, outside every
// namespace, is allowed.
// [CONTRACT] a name the Model calls resolves to one Tool: a root Tool can neither collide with a ToolSet's Tool nor capture a call meant for it.
func (r *toolRegistry) rootName(spec models.ToolSpec) *models.RuntimeError {
	for _, name := range []string{spec.ID, spec.Name} {
		if name == models.PickToolName || name == models.CallToolName {
			return runtimeError(models.CodeInvalidArgument, "Tool", "Tool name "+name+" is reserved", nil)
		}
		if set, _, qualified := splitQualified(name); qualified && r.setNamed(set) {
			return runtimeError(models.CodeInvalidArgument, "Tool", "Tool name "+name+" is in the namespace of ToolSet "+set, nil)
		}
	}
	return nil
}

func (r *toolRegistry) setNamed(name string) bool {
	return slices.ContainsFunc(r.sets, func(set *installedSet) bool { return set.name == name })
}

// reaches reports whether the Session has anything behind call: a ToolSet that
// is not active, or a source of WithPickSource. pick and call stay while it
// does, even when none of it is available or allowed now, so the Tool list
// stays the same.
func (r *toolRegistry) reaches() bool {
	return len(r.pickSources) > 0 || slices.ContainsFunc(r.sets, func(set *installedSet) bool { return set.mode != modeActive })
}

// installSets takes in the ToolSets of configs, in install order. A ToolSet
// whose Spec fails, or whose name is empty, holds a dot or repeats another's,
// fails them all.
func (r *toolRegistry) installSets(configs []toolSetConfig) error {
	for _, config := range configs {
		spec, failure := toolSetSpec(config.set)
		if failure != nil {
			return failure
		}
		// Normalize before the uniqueness check so "files" and " files " are
		// the same ToolSet and qualified Tool IDs never contain stray spaces.
		name := strings.TrimSpace(spec.Name)
		switch {
		case name == "":
			return runtimeError(models.CodeInvalidArgument, "ToolSet", "ToolSet name is empty", nil)
		case strings.Contains(name, "."):
			return runtimeError(models.CodeInvalidArgument, "ToolSet", "ToolSet name cannot contain a dot: "+name, nil)
		case r.setNamed(name):
			return runtimeError(models.CodeInvalidArgument, "ToolSet", "duplicate ToolSet name: "+name, nil)
		}
		r.sets = append(r.sets, &installedSet{set: config.set, name: name, mode: config.mode})
		r.got.sets = append(r.got.sets, setAnswer{description: spec.Description})
	}
	return nil
}
