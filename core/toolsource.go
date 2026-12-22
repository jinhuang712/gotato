package core

import (
	"context"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/jinhuang712/gotato/models"
)

// WithToolSource installs a dynamic Tool source.
func WithToolSource(source ToolSource) SessionOption {
	return func(c *sessionConfig) error {
		if source == nil {
			return runtimeError(models.CodeInvalidArgument, "WithToolSource", "source is nil", nil)
		}
		c.toolSources = append(c.toolSources, source)
		return nil
	}
}

// Tools reports the Tools the Session exposes to its Model, as a snapshot
// sorted by ID. While the Session is idle it is the set its next Turn offers;
// during a Run it is the set of the most recent Turn. A Tool behind call is not
// among them; ToolSets lists those of a ToolSet.
func (a *Session) Tools() []models.ToolSpec {
	a.tools.mu.Lock()
	defer a.tools.mu.Unlock()
	specs := a.tools.registry.visibleSpecs()
	sort.Slice(specs, func(i, j int) bool { return specs[i].ID < specs[j].ID })
	return specs
}

// ToolSetStatus is what a Session knows of one installed ToolSet.
type ToolSetStatus struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	// Unavailable is true when the ToolSet failed its last resolution; it then
	// holds no Tools.
	Unavailable bool `json:"unavailable,omitempty"`
	// Tools are the ToolSet's Tools in ID order, under their qualified IDs.
	Tools []models.ToolSpec `json:"tools,omitempty"`
}

// ToolSets reports every installed ToolSet as the last resolution left it, in
// install order. A Tool above the Effect cap is left out, as it is never
// offered. A Tool the WithToolFilter keep refuses is still listed, so a
// caller can name it to switch it back on.
func (a *Session) ToolSets() []ToolSetStatus {
	a.tools.mu.Lock()
	defer a.tools.mu.Unlock()
	return a.tools.registry.toolSetStatus()
}

func (r *toolRegistry) hasSources() bool { return len(r.sources)+len(r.pickSources) > 0 }

// suppliedTools is what the ToolSources of a Session supplied: the Tools its
// requests declare, and the Tools behind call.
type suppliedTools struct{ declared, reached []toolEntry }

// collectSources asks every ToolSource for its Tools and takes them in. A
// failure, a panic or a bad Tool of any ToolSource fails them all together, as
// one source. It asks them concurrently without holding a lock: a ToolSource
// may be slow. The Tools keep the order of the ToolSources.
func (r *toolRegistry) collectSources(ctx context.Context) (suppliedTools, error) {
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
	for _, sourceErr := range failures {
		if sourceErr == nil {
			continue
		}
		if failure := contextFailure(ctx, "ToolSource"); failure != nil {
			return suppliedTools{}, failure
		}
		return suppliedTools{}, runtimeError(models.CodeToolResolutionFailure, "ToolSource", PublicText(sourceErr, "ToolSource failed"), sourceErr)
	}
	declared, err := intake("ToolSource", slices.Concat(supplied[:len(r.sources)]...), r.rootTools, r.rootName)
	if err != nil {
		return suppliedTools{}, err
	}
	reached, err := intake("WithPickSource", slices.Concat(supplied[len(r.sources):]...), slices.Concat(r.rootTools, declared), r.rootName)
	return suppliedTools{declared: declared, reached: reached}, err
}

// rootName refuses a name a Tool of the root surface (WithTools, a ToolSource)
// cannot take, by its ID or its Name: pick or call, or a name under the
// namespace of an installed ToolSet. A dotted name of your own, outside every
// namespace, is allowed.
// [CONTRACT] a name the Model calls resolves to one Tool: a root Tool can neither collide with a ToolSet's Tool nor capture a call meant for it.
func (r *toolRegistry) rootName(spec models.ToolSpec) error {
	for _, name := range []string{spec.ID, spec.Name} {
		if name == models.PickToolName || name == models.CallToolName {
			return runtimeError(models.CodeInvalidArgument, "Tool", "Tool name "+name+" is reserved", nil)
		}
		for _, state := range r.sets {
			if strings.HasPrefix(name, state.spec.Name+".") {
				return runtimeError(models.CodeInvalidArgument, "Tool", "Tool name "+name+" is in the namespace of ToolSet "+state.spec.Name, nil)
			}
		}
	}
	return nil
}

// refreshSources swaps in the Tools collectSources took in and the filter's
// answer kept, and rebuilds visibility.
func (r *toolRegistry) refreshSources(supplied suppliedTools, kept map[string]bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sourceTools, r.pickTools, r.kept = supplied.declared, supplied.reached, kept
	r.rebuild()
}
