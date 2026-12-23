// Package profile holds the definitions a service runs its Sessions from, and
// where they come from.
//
// An AgentProfile is a kind of Agent, like a process: its model, instruction,
// tools, cap and limits. A TaskSpec is a job that runs again, like a thread of
// that process: its AgentProfile, a Background, and bounds that only narrow.
// Each is registered in a Registry one of two ways, inline as a Go value or from
// a store by name, and the Registry answers one lookup. A stored definition is
// data only (names of tools, ToolSets and a model), resolved through a Catalog
// the service fills with its Go values: a row selects what the code offers and
// never adds to it.
//
// The core runs without this package. A host that rebuilds a Session by name
// on any Instance needs at least one AgentProfile registered in code.
package profile

import (
	"slices"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
)

// DefaultRunTimeout is how long a Run may last when neither the AgentProfile's
// RunTimeout, the TaskSpec's nor the request's Timeout says otherwise.
const DefaultRunTimeout = 30 * time.Minute

// ToolSetMode says how the Model sees one of an AgentProfile's ToolSets. The
// zero value is ToolSetListed.
type ToolSetMode string

// The ways a ToolSet is installed.
const (
	// ToolSetListed: the catalog lists the ToolSet's description and all its
	// Tool names, and the Model finds the Tools it needs with pick and runs
	// them with call.
	ToolSetListed ToolSetMode = "listed"
	// ToolSetFolded: the catalog shows only the description and a count; the
	// Model lists the Tools by giving pick the ToolSet's name.
	ToolSetFolded ToolSetMode = "folded"
	// ToolSetActive: every Tool is visible always, as if it were a base Tool,
	// never in the catalog.
	ToolSetActive ToolSetMode = "active"
)

// valid reports whether the mode is one of the three, or empty (listed).
func (m ToolSetMode) valid() bool {
	switch m {
	case "", ToolSetListed, ToolSetFolded, ToolSetActive:
		return true
	}
	return false
}

// ToolSet is a models.ToolSet an AgentProfile installs, with how the Model
// sees it.
type ToolSet struct {
	Set  models.ToolSet
	Mode ToolSetMode
}

// AgentProfile is a named, reusable definition of an Agent: the model,
// instruction, tools, cap and limits its Sessions run. The Runner builds a live
// Session from it for each Run, and builds every core.SessionOption itself:
// nothing a profile holds is a function that runs after the Runner's own
// options, so a profile cannot replace the Writer, the cap or a Tool a Session
// switched off. A Session has no instruction or ceiling of its own; another one
// is another AgentProfile. How the host keeps its Sessions (warm time, the
// time-away notice) is the host's setting, not the profile's.
// Sharing a Model client between profiles and Runs is expected; nothing here is
// mutable Run state.
//
// Four fields give a profile its Tools; each has one job:
//   - Tools: Go Tools (models.NewFuncTool and the like), fixed for the
//     profile's life.
//   - ToolSets: a models.ToolSet, such as an MCP server's, and how the Model
//     sees it (listed or folded behind pick, or always visible).
//   - ToolSources: Tools that change between Turns, asked again at the
//     start of each Turn. A ToolSet is not a ToolSources entry.
//   - PickSources: Tools that change between Turns and that no request
//     declares. The Model finds them with pick and runs them with call. In
//     such a profile read_result and read_segment are behind call too.
//
// A profile read from a store has the fields that are data: Name, Instruction,
// ModelName and Model, Tools and ToolSets chosen from the Catalog, MaxEffect,
// Sampling, RunTimeout, Limits and the numbers of Compact. The rest holds Go
// values and is set inline only.
type AgentProfile struct {
	Name string
	// Model is the model client. ModelName is its name in the Catalog, which a
	// stored profile names, and the label the Runner records for a Session.
	Model       models.Model
	ModelName   string
	Instruction string
	// Tools are Go Tools, the same for every Turn.
	Tools []models.Tool
	// ToolSets are the ToolSets the profile installs, each with a Mode. A Tool of
	// one is under MaxEffect like any other.
	ToolSets []ToolSet
	// ToolSources supply Tools that change between Turns (core.ToolSource).
	// Tools, ToolSources, read_result and read_segment are one ToolSource to
	// the Session: a Tool ID that two of them supply fails it whole, as any
	// bad Tool does (models.Tool). A ToolSet goes in ToolSets instead.
	ToolSources []core.ToolSource
	// PickSources supply Tools behind call (core.WithPickSource). With one and
	// no ReadBack of the profile's own, read_result and read_segment are
	// behind call as well, and a spilled result, a Segment and a page tell the
	// Model the call that runs them. The two keep their names, their Effect
	// and what they return.
	PickSources []core.ToolSource
	// ToolSearcher replaces the built-in search of pick
	// (core.ToolSearcher). Nil keeps the built-in one.
	ToolSearcher core.ToolSearcher
	// MaxEffect is the highest Effect a Tool of this profile may have. A Tool
	// above it is hidden from the model and from Runner.Tools, and no Session
	// can switch it on. Empty means no cap (core.WithMaxEffect).
	MaxEffect models.ToolEffect
	// Sampling is the sampling and reasoning hints sent on every model call
	// of the profile's Sessions, over the Model's own defaults
	// (core.WithSampling). It sets hints only, never a model's Facts.
	Sampling models.Sampling
	// Extensions are installed after the Runner's own, in this order
	// (core.WithExtension).
	Extensions []any
	// ContextBuilder defaults to core.FullHistoryContext().
	ContextBuilder core.ContextBuilder
	Limits         *core.Limits
	// ReadBack replaces the Tools that read back a Segment's Messages and a
	// spilled Tool Result, and the page size of that read (core.ReadBack).
	// Nil keeps the Runner's own, compaction.ReadBack over its store. The
	// Tools of a ReadBack set here are declared, with PickSources or without.
	ReadBack core.ReadBack
	// RunTimeout bounds one Run of this profile; the Run settles as
	// deadline_exceeded. Zero means DefaultRunTimeout, negative means no
	// deadline. A RunRequest's Timeout replaces it, and a deadline on the
	// caller's context that comes sooner ends the Run sooner. The core sets
	// no Run deadline of its own: there a Run's deadline is its ctx.
	RunTimeout time.Duration
	// Compact is how the profile's Sessions compact: the frame and its parts
	// (compaction.Compactor). Its numbers say when they compact by themselves:
	// past the ceiling, which is the Model's window less a reserve unless
	// CeilingTokens sets one (a negative CeilingTokens turns it off); when a Run
	// ends past the soft ceiling, which is the Model's price tier unless
	// SoftCeilingTokens sets one; and once when the provider refuses a request as
	// too long. The ceiling is the profile's alone: no Session overrides it.
	//
	// A part left nil is its default. A part the profile sets replaces that step
	// alone, and the frame keeps the guarantees whatever it returns. A Recap
	// writer that names no Model gets the profile's.
	Compact compaction.Compactor
}

// validate checks what cannot work as set, once the profile is a value: the
// Registry calls it for every profile it hands out, inline or from a store.
func (p AgentProfile) validate() error {
	if strings.TrimSpace(p.Name) == "" {
		return invalidf("AgentProfile.Name is empty")
	}
	if p.Model == nil {
		return invalidf("AgentProfile %q has no Model", p.Name)
	}
	if !p.MaxEffect.Valid() {
		return invalidf("AgentProfile %q has unknown MaxEffect %q", p.Name, p.MaxEffect)
	}
	for _, list := range []struct {
		field string
		at    int
	}{
		{"Tools", firstNil(p.Tools)},
		{"ToolSources", firstNil(p.ToolSources)},
		{"PickSources", firstNil(p.PickSources)},
		{"Extensions", firstNil(p.Extensions)},
	} {
		if list.at >= 0 {
			return invalidf("AgentProfile %q has a nil at %s[%d]", p.Name, list.field, list.at)
		}
	}
	for i, set := range p.ToolSets {
		if set.Set == nil {
			return invalidf("AgentProfile %q has a nil at ToolSets[%d]", p.Name, i)
		}
		if !set.Mode.valid() {
			return invalidf("AgentProfile %q has unknown ToolSet Mode %q", p.Name, set.Mode)
		}
	}
	return nil
}

// firstNil is the index of the first nil in list, or -1.
func firstNil[T any](list []T) int {
	return slices.IndexFunc(list, func(entry T) bool { return any(entry) == nil })
}
