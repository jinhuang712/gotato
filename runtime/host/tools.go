package host

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

// ToolEntry describes one Tool of an Agent as seen by a Session.
//
// A Tool of a ToolSet carries the ToolSet's name, and Active is false when the
// Session switched it off. A ToolSet that failed its last resolution is one
// entry with the ToolSet's name as Spec.ID and Unavailable set.
type ToolEntry struct {
	Spec        models.ToolSpec `json:"spec"`
	Active      bool            `json:"active"`
	ToolSet     string          `json:"toolset,omitempty"`
	Unavailable bool            `json:"unavailable,omitempty"`
}

// Tools describes the Tool surface of an Agent as a Session sees it.
// sessionID may be empty for the Agent's default surface. A Tool above the
// Agent's MaxEffect is not listed. When the ToolSets do not answer in time, it
// returns the Agent's own Tools with a deadline_exceeded error.
func (r *Runner) Tools(ctx context.Context, agentName, sessionID string) ([]ToolEntry, error) {
	s, agent, err := r.openForTools(ctx, agentName, sessionID)
	if err != nil {
		return nil, err
	}
	filter := &sessionTools{agent: agent, session: s}
	entries, err := agentToolEntries(ctx, agent, filter)
	if err != nil {
		return nil, err
	}
	if s == nil {
		return entries, nil
	}
	return r.addLiveToolEntries(ctx, s, filter, entries)
}

// openForTools opens the Record of sessionID, unless it is empty, and finds the
// AgentProfile: the one called name, else the Session's.
func (r *Runner) openForTools(ctx context.Context, name, sessionID string) (*record.Record, profile.AgentProfile, error) {
	var s *record.Record
	if sessionID != "" {
		var err error
		s, err = store.Open(ctx, r.store.Records, sessionID)
		if err != nil {
			return nil, profile.AgentProfile{}, storeFailureOf(ctx, err)
		}
	}
	var agent profile.AgentProfile
	var err error
	if name == "" && s != nil {
		agent, err = r.agentOf(ctx, s)
	} else {
		agent, err = r.agentNamed(ctx, name)
	}
	return s, agent, err
}

// agentToolEntries lists the Tools the AgentProfile offers, as a Session sees
// them, and refuses a Tool ID that two parts of the AgentProfile supply.
func agentToolEntries(ctx context.Context, agent profile.AgentProfile, filter *sessionTools) ([]ToolEntry, error) {
	entries := make([]ToolEntry, 0)
	offered, err := (&sessionTools{agent: agent}).all(ctx)
	if err != nil {
		return nil, err
	}
	for _, tool := range offered {
		// [CONTRACT] the listing refuses the surface a Session refuses: a Tool ID two parts of the Agent supply.
		if listed(entries, tool.spec.ID) {
			return nil, models.ErrorOf(models.CodeInvalidArgument, "host: Agent "+agent.Name+" has two Tools with ID "+tool.spec.ID)
		}
		entries = append(entries, ToolEntry{Spec: tool.spec, Active: filter.active(tool.spec.ID)})
	}
	return entries, nil
}

// listed reports whether entries has the Tool toolID.
func listed(entries []ToolEntry, toolID string) bool {
	return slices.ContainsFunc(entries, func(e ToolEntry) bool { return e.Spec.ID == toolID })
}

// addLiveToolEntries adds what the live Session of a Record holds to entries:
// every Tool of every ToolSet, switched off or not, and pick and call, the
// description of pick being the catalog.
func (r *Runner) addLiveToolEntries(ctx context.Context, s *record.Record, filter *sessionTools, entries []ToolEntry) ([]ToolEntry, error) {
	agent := filter.agent
	live, done, err := r.toolSession(ctx, agent, s)
	if models.IsCode(err, models.CodeDeadlineExceeded) {
		return entries, err
	}
	if err != nil {
		return nil, err
	}
	defer done()
	entries = append(entries, toolSetEntries(live, filter)...)
	// The live Session declares no Tool of a source behind call, so those it is offered are asked for here.
	behindCall := []core.ToolSource{pickedTools{filter}}
	if readsThroughCall(agent) {
		behindCall = append(behindCall, r.readBack(agent, s))
	}
	picked, err := toolSpecsOf(ctx, behindCall)
	if err != nil {
		return nil, err
	}
	for _, offered := range append(live.Tools(), picked...) {
		if !listed(entries, offered.ID) {
			entries = append(entries, ToolEntry{Spec: offered, Active: true})
		}
	}
	slices.SortFunc(entries, func(a, b ToolEntry) int { return cmp.Compare(a.Spec.ID, b.Spec.ID) })
	return entries, nil
}

// toolSession builds the live Session of s to ask it for its Tools, not to run
// it, within the time the ToolSets have to answer (Config.ToolSetTimeout). done
// ends it.
func (r *Runner) toolSession(ctx context.Context, agent profile.AgentProfile, s *record.Record) (live *core.Session, done func(), err error) {
	toolCtx, cancel := r.toolSetContext(ctx)
	live, _, err = r.buildSession(toolCtx, agent, s, buildConfig{})
	if err != nil {
		cancel()
		if toolSetsTimedOut(ctx, err) {
			err = toolSetsTimeout(err)
		}
		return nil, nil, err
	}
	return live, func() {
		_ = live.Close(context.Background())
		cancel()
	}, nil
}

// toolSpecsOf are the specs of the Tools that sources supply now.
func toolSpecsOf(ctx context.Context, sources []core.ToolSource) ([]models.ToolSpec, error) {
	var specs []models.ToolSpec
	for _, source := range sources {
		offered, err := source.Tools(ctx)
		if err != nil {
			return nil, err
		}
		for _, tool := range offered {
			spec, err := specOf(tool)
			if err != nil {
				return nil, err
			}
			specs = append(specs, spec)
		}
	}
	return specs, nil
}

// toolSetEntries lists the tools of a live Session's ToolSets, with whether
// the Session switched each off. A ToolSet that is unavailable now is one
// entry of its own.
func toolSetEntries(live *core.Session, filter *sessionTools) []ToolEntry {
	var entries []ToolEntry
	for _, set := range live.ToolSets() {
		if set.Unavailable {
			entries = append(entries, ToolEntry{Spec: models.ToolSpec{ID: set.Name, Name: set.Name, Description: set.Description}, Active: true, ToolSet: set.Name, Unavailable: true})
			continue
		}
		for _, spec := range set.Tools {
			entries = append(entries, ToolEntry{Spec: spec, Active: filter.active(spec.ID), ToolSet: set.Name})
		}
	}
	return entries
}

// SetToolActive records a Session-level activation change and writes it as
// the Session's writer, under the Session lock. It names a tool of the Agent
// or of one of its ToolSets, which the Session resolves to find it; a ToolSet
// that is unavailable now cannot be asked, so its tools are named again once
// it answers.
func (r *Runner) SetToolActive(ctx context.Context, sessionID, toolID string, active bool) (ToolEntry, error) {
	// The lookup may ask the ToolSets over the network, so it is made before
	// the Session lock, on a read of the Record, and under its own bound.
	// What the lock guards is the write of the switch.
	read, err := store.Open(ctx, r.store.Records, sessionID)
	if err != nil {
		return ToolEntry{}, storeFailureOf(ctx, err)
	}
	agent, err := r.agentOf(ctx, read)
	if err != nil {
		return ToolEntry{}, err
	}
	entry, err := r.lookupTool(ctx, agent, read, toolID)
	if err != nil {
		return ToolEntry{}, err
	}
	value := ""
	if !active {
		value = toolInactive
	}
	err = r.withClaim(ctx, sessionID, r.bounds.Queue, func(c *claimed) error {
		c.writer.Record().Set(metaToolPrefix+toolID, value)
		return nil
	})
	if err != nil {
		return ToolEntry{}, err
	}
	entry.Active = active
	return entry, nil
}

// lookupTool finds toolID among the Agent's own Tools, then among its
// ToolSets' tools. An unknown tool is an error.
func (r *Runner) lookupTool(ctx context.Context, agent profile.AgentProfile, read *record.Record, toolID string) (ToolEntry, error) {
	entry, found, err := findAgentTool(ctx, agent, toolID)
	if err == nil && !found {
		entry, found, err = r.findSetTool(ctx, agent, read, toolID)
	}
	if err != nil {
		return ToolEntry{}, err
	}
	if !found {
		// Refused before the Session is claimed, so an unknown tool writes nothing.
		return ToolEntry{}, models.ErrorOf(models.CodeInvalidArgument, "host: unknown tool "+toolID)
	}
	return entry, nil
}

// findAgentTool looks for toolID among the Tools the Agent offers.
func findAgentTool(ctx context.Context, agent profile.AgentProfile, toolID string) (entry ToolEntry, found bool, err error) {
	offered, err := (&sessionTools{agent: agent}).all(ctx)
	if err != nil {
		return ToolEntry{}, false, err
	}
	i := slices.IndexFunc(offered, func(tool offeredTool) bool { return tool.spec.ID == toolID })
	if i < 0 {
		return ToolEntry{}, false, nil
	}
	return ToolEntry{Spec: offered[i].spec}, true, nil
}

// toolSetContext bounds the ToolSet resolution of one call by the Runner's
// ToolSetTimeout.
func (r *Runner) toolSetContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if r.toolSetTimeout < 0 {
		return context.WithCancel(ctx)
	}
	return context.WithTimeout(ctx, r.toolSetTimeout)
}

// toolSetsTimedOut reports whether err is the ToolSet bound running out while
// the caller's own ctx is still live.
func toolSetsTimedOut(ctx context.Context, err error) bool {
	return ctx.Err() == nil && (errors.Is(err, context.DeadlineExceeded) || models.IsCode(err, models.CodeDeadlineExceeded))
}

// toolSetsTimeout is the error of a ToolSet bound that ran out.
func toolSetsTimeout(cause error) error {
	return foreignError(models.CodeDeadlineExceeded, "host: the tool sets did not answer in time", cause)
}

// findSetTool looks for toolID among the tools of the Agent's ToolSets, which
// a live Session resolves.
func (r *Runner) findSetTool(ctx context.Context, agent profile.AgentProfile, s *record.Record, toolID string) (entry ToolEntry, found bool, err error) {
	live, done, err := r.toolSession(ctx, agent, s)
	if err != nil {
		return ToolEntry{}, false, err
	}
	defer done()
	return setToolOf(live.ToolSets(), toolID)
}

// setToolOf looks for toolID among the tools of sets. A name inside an
// unavailable ToolSet is an error that says so.
func setToolOf(sets []core.ToolSetStatus, toolID string) (entry ToolEntry, found bool, err error) {
	for _, set := range sets {
		if set.Unavailable && strings.HasPrefix(toolID, set.Name+".") {
			return ToolEntry{}, false, models.ErrorOf(models.CodeInvalidArgument, "host: tool set "+set.Name+" is unavailable now; "+toolID+" cannot be checked")
		}
		for _, tool := range set.Tools {
			if tool.ID == toolID {
				return ToolEntry{Spec: tool, ToolSet: set.Name}, true, nil
			}
		}
	}
	return ToolEntry{}, false, nil
}
