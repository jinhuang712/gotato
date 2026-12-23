package core

import (
	"slices"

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
	specs := cloneToolSpecs(a.tools.view.Load().specs())
	slices.SortFunc(specs, compareSpecs)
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
	sets := slices.Clone(a.tools.view.Load().sets)
	for i := range sets {
		sets[i].Tools = cloneToolSpecs(sets[i].Tools)
	}
	return sets
}
