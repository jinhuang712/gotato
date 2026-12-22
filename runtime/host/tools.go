package host

import (
	"context"
	"errors"
	"slices"
	"sort"
	"strings"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

// Tools describes the Tool surface of an Agent as a Session sees it.
// sessionID may be empty for the Agent's default surface. A Tool above the
// Agent's MaxEffect is not listed.
func (r *Runner) Tools(ctx context.Context, agent, sessionID string) ([]ToolEntry, error) {
	s, spec, err := r.openForTools(ctx, agent, sessionID)
	if err != nil {
		return nil, err
	}
	filter := &sessionTools{spec: spec, session: s}
	entries, err := agentToolEntries(ctx, spec, filter)
	if err != nil {
		return nil, err
	}
	if s == nil {
		return entries, nil
	}
	return r.addLiveToolEntries(ctx, spec, s, filter, entries)
}

// openForTools opens the Record of sessionID, unless it is empty, and finds the
// AgentProfile: the one named, else the Session's.
func (r *Runner) openForTools(ctx context.Context, agent, sessionID string) (*record.Record, profile.AgentProfile, error) {
	var s *record.Record
	if sessionID != "" {
		var err error
		s, err = store.Open(ctx, r.store.Records, sessionID)
		if err != nil {
			return nil, profile.AgentProfile{}, storeFailureOf(ctx, err)
		}
	}
	var spec profile.AgentProfile
	var err error
	if agent == "" && s != nil {
		spec, err = r.agentOf(ctx, s)
	} else {
		spec, err = r.agentNamed(ctx, agent)
	}
	return s, spec, err
}

// agentToolEntries lists the Tools the AgentProfile offers, as a Session sees
// them, and refuses a Tool ID that two parts of the AgentProfile supply.
func agentToolEntries(ctx context.Context, spec profile.AgentProfile, filter *sessionTools) ([]ToolEntry, error) {
	entries := make([]ToolEntry, 0)
	offered, err := (&sessionTools{spec: spec}).all(ctx)
	if err != nil {
		return nil, err
	}
	for _, tool := range offered {
		toolSpec, err := specOf(tool)
		if err != nil {
			return nil, err
		}
		// [CONTRACT] the listing refuses the surface a Session refuses: a Tool ID two parts of the Agent supply.
		if slices.ContainsFunc(entries, func(e ToolEntry) bool { return e.Spec.ID == toolSpec.ID }) {
			return nil, models.ErrorOf(models.CodeInvalidArgument, "host: Agent "+spec.Name+" has two Tools with ID "+toolSpec.ID)
		}
		entries = append(entries, ToolEntry{Spec: toolSpec, Active: filter.active(toolSpec.ID)})
	}
	return entries, nil
}

// addLiveToolEntries adds what the live Session of a Record holds to entries.
func (r *Runner) addLiveToolEntries(ctx context.Context, spec profile.AgentProfile, s *record.Record, filter *sessionTools, entries []ToolEntry) ([]ToolEntry, error) {
	// The live Session says what the Agent's ToolSets hold: every tool of every ToolSet, switched off
	// or not, and pick and call, the description of pick being the catalog.
	toolCtx, cancel := r.toolSetContext(ctx)
	defer cancel()
	live, _, err := r.buildSession(toolCtx, spec, s, buildConfig{})
	if err != nil {
		if r.toolSetsTimedOut(ctx, err) {
			// The Agent's own tools are listed; the error says the ToolSets did not answer.
			return entries, toolSetsTimeout(err)
		}
		return nil, err
	}
	defer func() { _ = live.Close(context.Background()) }()
	entries = append(entries, toolSetEntries(live, filter)...)
	// The live Session declares no Tool of a source behind call, so those it is offered are asked for here.
	behindCall := []core.ToolSource{pickedTools{filter}}
	if readsThroughCall(spec) {
		behindCall = append(behindCall, r.readBack(spec, s))
	}
	picked, err := toolSpecsOf(ctx, behindCall)
	if err != nil {
		return nil, err
	}
	for _, offered := range append(live.Tools(), picked...) {
		if !slices.ContainsFunc(entries, func(e ToolEntry) bool { return e.Spec.ID == offered.ID }) {
			entries = append(entries, ToolEntry{Spec: offered, Active: true})
		}
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Spec.ID < entries[j].Spec.ID })
	return entries, nil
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
	spec, err := r.agentOf(ctx, read)
	if err != nil {
		return ToolEntry{}, err
	}
	found, result, err := r.lookupTool(ctx, spec, read, toolID)
	if err != nil {
		return ToolEntry{}, err
	}
	value := ""
	if !active {
		value = "inactive"
	}
	if err := r.writeToolSwitch(ctx, sessionID, spec, metaToolPrefix+toolID, value); err != nil {
		return ToolEntry{}, err
	}
	result.Spec, result.Active = *found, active
	return result, nil
}

// lookupTool finds toolID among the Agent's own Tools, then among its
// ToolSets' tools. It returns the tool's spec, and an entry with its ToolSet;
// an unknown tool is an error.
func (r *Runner) lookupTool(ctx context.Context, spec profile.AgentProfile, read *record.Record, toolID string) (*models.ToolSpec, ToolEntry, error) {
	var result ToolEntry
	found, err := findAgentTool(ctx, spec, toolID)
	if err != nil {
		return nil, ToolEntry{}, err
	}
	if found == nil {
		found, result.ToolSet, err = r.findSetTool(ctx, spec, read, toolID)
		if err != nil {
			return nil, ToolEntry{}, err
		}
	}
	if found == nil {
		// Refused before the Session is claimed, so an unknown tool writes nothing.
		return nil, ToolEntry{}, models.ErrorOf(models.CodeInvalidArgument, "host: unknown tool "+toolID)
	}
	return found, result, nil
}

// findAgentTool looks for toolID among the Tools the Agent offers, nil when
// none has it.
func findAgentTool(ctx context.Context, spec profile.AgentProfile, toolID string) (*models.ToolSpec, error) {
	offered, err := (&sessionTools{spec: spec}).all(ctx)
	if err != nil {
		return nil, err
	}
	for _, tool := range offered {
		ts, err := specOf(tool)
		if err != nil {
			return nil, err
		}
		if ts.ID == toolID {
			return &ts, nil
		}
	}
	return nil, nil
}

// writeToolSwitch sets the Session's metadata key to value as its writer,
// under the Session lock.
func (r *Runner) writeToolSwitch(ctx context.Context, sessionID string, spec profile.AgentProfile, key, value string) error {
	return r.withSessionLock(ctx, sessionID, func() error {
		writer, early, _, err := r.acquire(ctx, sessionID)
		if err != nil {
			return err
		}
		s := writer.Record()
		held, _ := s.Get(metaAgent)
		r.publishOpened(writer, early, held)
		s.Set(key, value)
		err = r.releaseWriter(ctx, writer)
		if err == nil {
			r.keepWarm(writer, spec)
		}
		return err
	})
}

// toolSetContext bounds the ToolSet resolution of one call by the Runner's
// ToolSetTimeout.
func (r *Runner) toolSetContext(ctx context.Context) (context.Context, context.CancelFunc) {
	d := r.toolSetTimeout
	if d == 0 {
		d = DefaultToolSetTimeout
	}
	if d < 0 {
		return context.WithCancel(ctx)
	}
	return context.WithTimeout(ctx, d)
}

// toolSetsTimedOut reports whether err is the ToolSet bound running out while
// the caller's own ctx is still live.
func (r *Runner) toolSetsTimedOut(ctx context.Context, err error) bool {
	return ctx.Err() == nil && (errors.Is(err, context.DeadlineExceeded) || models.IsCode(err, models.CodeDeadlineExceeded))
}

// toolSetsTimeout is the error of a ToolSet bound that ran out.
func toolSetsTimeout(cause error) error {
	return foreignError(models.CodeDeadlineExceeded, "host: the tool sets did not answer in time", cause)
}

// findSetTool looks for toolID among the tools of the Agent's ToolSets, which
// a live Session resolves. It reports the tool's spec (nil when no ToolSet
// holds it) and its ToolSet. A name inside an unavailable ToolSet is an error
// that says so.
func (r *Runner) findSetTool(ctx context.Context, spec profile.AgentProfile, s *record.Record, toolID string) (*models.ToolSpec, string, error) {
	toolCtx, cancel := r.toolSetContext(ctx)
	defer cancel()
	live, _, err := r.buildSession(toolCtx, spec, s, buildConfig{})
	if err != nil {
		if r.toolSetsTimedOut(ctx, err) {
			return nil, "", toolSetsTimeout(err)
		}
		return nil, "", err
	}
	defer func() { _ = live.Close(context.Background()) }()
	return setToolOf(live.ToolSets(), toolID)
}

// setToolOf looks for toolID among the tools of sets, as findSetTool reports
// it.
func setToolOf(sets []core.ToolSetStatus, toolID string) (*models.ToolSpec, string, error) {
	for _, set := range sets {
		if set.Unavailable && strings.HasPrefix(toolID, set.Name+".") {
			return nil, "", models.ErrorOf(models.CodeInvalidArgument, "host: tool set "+set.Name+" is unavailable now; "+toolID+" cannot be checked")
		}
		for _, found := range set.Tools {
			if found.ID == toolID {
				return &found, set.Name, nil
			}
		}
	}
	return nil, "", nil
}
