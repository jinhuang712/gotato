package profile

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
)

// KindAgentProfile is the kind under which a store keeps AgentProfile
// documents (store.Definitions).
const KindAgentProfile = "agent_profile"

// KindTaskSpec is the kind of TaskSpec documents.
const KindTaskSpec = "task_spec"

// AgentProfileDoc is the stored shape of an AgentProfile: data only. It names a
// model, Tools and ToolSets, which a Catalog resolves, and holds numbers and
// text. The key a store keeps it under is the AgentProfile's name, so Name may
// be left out; when it is there it must match.
//
// A field of an AgentProfile that holds a Go value (ToolSources, Extensions,
// ToolSearcher, ContextBuilder, ReadBack and the parts of Compact) has no field
// here: it is set inline.
type AgentProfileDoc struct {
	Name        string `json:"name,omitempty"`
	Instruction string `json:"instruction,omitempty"`
	// Model is the model's name in the Catalog.
	Model string `json:"model"`
	// Tools are Tool IDs and ToolSets names, in the Catalog.
	Tools    []string     `json:"tools,omitempty"`
	ToolSets []ToolSetRef `json:"toolsets,omitempty"`
	// MaxEffect is a models.ToolEffect, such as "write_local".
	MaxEffect string          `json:"max_effect,omitempty"`
	Sampling  models.Sampling `json:"sampling,omitzero"`
	// RunTimeout is a Go duration, such as "10m". Empty is the default and a
	// negative one means no deadline.
	RunTimeout string `json:"run_timeout,omitempty"`
	// Limits are core.Limits, which has no field names of its own: its
	// Go names are the keys, and a duration is in nanoseconds.
	Limits  *core.Limits `json:"limits,omitempty"`
	Compact *CompactDoc  `json:"compact,omitempty"`
}

// ToolSetRef names a ToolSet of the Catalog and how the Model sees it.
type ToolSetRef struct {
	Name string      `json:"name"`
	Mode ToolSetMode `json:"mode,omitempty"`
}

// CompactDoc is the numbers of compaction.CompactPolicy a stored profile sets.
type CompactDoc struct {
	CeilingTokens       int  `json:"ceiling_tokens,omitempty"`
	SoftCeilingTokens   int  `json:"soft_ceiling_tokens,omitempty"`
	SegmentBudgetTokens int  `json:"segment_budget_tokens,omitempty"`
	DropReasoning       bool `json:"drop_reasoning,omitempty"`
	// Location is the name of a time zone, such as "Asia/Tokyo". Empty is UTC.
	Location string `json:"location,omitempty"`
}

// decodeAgentProfile reads the document stored under name as an AgentProfile,
// with the model, Tools and ToolSets resolved through the Catalog. It refuses a
// field it does not know, a name the Catalog lacks (ErrUnknownName), and a
// value that cannot work. It does not narrow or look anything else up: the
// Registry does that.
func decodeAgentProfile(name string, doc []byte, catalog *Catalog) (AgentProfile, error) {
	d, err := parseAgentProfileDoc(name, doc)
	if err != nil {
		return AgentProfile{}, err
	}
	model, err := catalog.modelNamed(d.Model)
	if err != nil {
		return AgentProfile{}, err
	}
	p := AgentProfile{
		Name: name, Model: model, ModelName: d.Model, Instruction: d.Instruction,
		MaxEffect: models.ToolEffect(d.MaxEffect), Sampling: d.Sampling, Limits: d.Limits,
	}
	if err := decodeToolRefs(&p, d, catalog); err != nil {
		return AgentProfile{}, err
	}
	if d.RunTimeout != "" {
		if p.RunTimeout, err = time.ParseDuration(d.RunTimeout); err != nil {
			return AgentProfile{}, invalidf("AgentProfile %q: run_timeout: %v", name, err)
		}
	}
	if err := decodeCompact(&p, d.Compact); err != nil {
		return AgentProfile{}, err
	}
	if err := p.validate(); err != nil {
		return AgentProfile{}, err
	}
	return p, nil
}

// parseAgentProfileDoc reads doc, which must be the document of name: one that
// names another AgentProfile was stored in the wrong place.
func parseAgentProfileDoc(name string, doc []byte) (AgentProfileDoc, error) {
	var d AgentProfileDoc
	if err := decodeStrict(doc, &d); err != nil {
		return AgentProfileDoc{}, invalidf("AgentProfile %q: %v", name, err)
	}
	if d.Name != "" && d.Name != name {
		return AgentProfileDoc{}, invalidf("AgentProfile %q: the document is named %q", name, d.Name)
	}
	return d, nil
}

// decodeToolRefs resolves the Tools and ToolSets d names through the Catalog into p.
func decodeToolRefs(p *AgentProfile, d AgentProfileDoc, catalog *Catalog) error {
	for _, id := range d.Tools {
		tool, err := catalog.toolNamed(id)
		if err != nil {
			return err
		}
		p.Tools = append(p.Tools, tool)
	}
	for _, ref := range d.ToolSets {
		set, err := catalog.toolSetNamed(ref.Name)
		if err != nil {
			return err
		}
		p.ToolSets = append(p.ToolSets, ToolSet{Set: set, Mode: ref.Mode})
	}
	return nil
}

// decodeCompact sets the CompactPolicy of p from c, and loads the time zone c
// names. A nil c leaves the defaults.
func decodeCompact(p *AgentProfile, c *CompactDoc) error {
	if c == nil {
		return nil
	}
	p.Compact.CompactPolicy = compaction.CompactPolicy{CeilingTokens: c.CeilingTokens, SoftCeilingTokens: c.SoftCeilingTokens,
		SegmentBudgetTokens: c.SegmentBudgetTokens, DropReasoning: c.DropReasoning}
	if c.Location == "" {
		return nil
	}
	loc, err := time.LoadLocation(c.Location)
	if err != nil {
		return invalidf("AgentProfile %q: compact.location: %v", p.Name, err)
	}
	p.Compact.Location = loc
	return nil
}

// EncodeAgentProfile writes p as a document a store can keep, naming its model
// by ModelName and its Tools and ToolSets by their IDs and names. It returns
// ErrNotData for a profile that holds Go values a document cannot carry
// (ToolSources, Extensions, a ToolSearcher, ContextBuilder, ReadBack or a part
// of Compact), for one with no ModelName, whose model is a Go value alone, and
// for a Compact that sets a window, which the Runner fills from the model, or a
// time zone that is known by no name everywhere, such as time.Local.
// decodeAgentProfile reads it back through a Catalog that holds the same names.
func EncodeAgentProfile(p AgentProfile) ([]byte, error) {
	if holdsGoValues(p) || p.ModelName == "" || p.Compact.WindowTokens != 0 || !hasZoneName(p.Compact.Location) {
		return nil, fmt.Errorf("%w: AgentProfile %q", ErrNotData, p.Name)
	}
	d := AgentProfileDoc{
		Name: p.Name, Instruction: p.Instruction, Model: p.ModelName, MaxEffect: string(p.MaxEffect),
		Sampling: p.Sampling, Limits: p.Limits, Compact: encodeCompact(p.Compact),
	}
	for _, tool := range p.Tools {
		d.Tools = append(d.Tools, tool.Spec().ID)
	}
	for _, set := range p.ToolSets {
		d.ToolSets = append(d.ToolSets, ToolSetRef{Name: set.Set.Spec().Name, Mode: set.Mode})
	}
	if p.RunTimeout != 0 {
		d.RunTimeout = p.RunTimeout.String()
	}
	return json.Marshal(d)
}

// holdsGoValues reports whether p is made of more than data: a part of it is
// code that no document can name.
func holdsGoValues(p AgentProfile) bool {
	c := p.Compact
	return len(p.ToolSources)+len(p.PickSources)+len(p.Extensions) > 0 ||
		slices.ContainsFunc([]any{p.ToolSearcher, p.ContextBuilder, p.ReadBack, c.Trigger, c.Cut, c.Builder, c.Recap, c.Merge}, func(part any) bool { return part != nil })
}

// hasZoneName reports whether every Instance finds loc by its name. A nil one is
// UTC.
func hasZoneName(loc *time.Location) bool {
	if loc == nil {
		return true
	}
	name := loc.String()
	_, err := time.LoadLocation(name)
	return err == nil && name != "" && name != time.Local.String()
}

// encodeCompact is the document of c, or nil when c sets nothing.
func encodeCompact(c compaction.Compactor) *CompactDoc {
	d := CompactDoc{CeilingTokens: c.CeilingTokens, SoftCeilingTokens: c.SoftCeilingTokens,
		SegmentBudgetTokens: c.SegmentBudgetTokens, DropReasoning: c.DropReasoning}
	if c.Location != nil {
		d.Location = c.Location.String()
	}
	if d == (CompactDoc{}) {
		return nil
	}
	return &d
}

// decodeStrict reads one JSON value into v and refuses a field v does not have
// and anything after the value.
func decodeStrict(doc []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(doc))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return errors.New("unexpected data after the document")
	}
	return nil
}
