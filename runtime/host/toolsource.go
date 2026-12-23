package host

import (
	"cmp"
	"context"
	"slices"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/record"
)

// sessionTools is the ToolSource a live Session sees: its Agent's
// static Tools and ToolSources within its MaxEffect, minus the ones the
// Session deactivated. It is re-read at every Turn boundary like any
// ToolSource. It is one source to the Session: a Tool ID that two of its
// parts both supply fails it whole, as any bad Tool does, and neither Tool is
// kept in place of the other.
type sessionTools struct {
	spec    profile.AgentProfile
	session *record.Record
}

// readBack is the core.ReadBack of a live Session of the AgentProfile spec:
// the profile's own when it sets one, else the default compaction.ReadBack over
// the Runner's store, so the Messages a Segment closed and the body of a
// spilled result are read back from the Record or from the store, in the zone
// of the Segments' times.
func (r *Runner) readBack(spec profile.AgentProfile, rec *record.Record) core.ReadBack {
	if spec.ReadBack != nil {
		return spec.ReadBack
	}
	return agentReadBack{
		Originals: compaction.OriginalsOf(rec, r.store.Records), Location: spec.Compact.Location, ThroughCall: readsThroughCall(spec),
		hasTools: len(spec.Tools)+len(spec.ToolSources)+len(spec.PickSources)+len(spec.ToolSets) > 0,
	}
}

// readsThroughCall reports whether the Sessions of the AgentProfile spec reach
// read_result and read_segment with pick and call, which the profile's
// PickSources declare anyway. A ReadBack of the profile's own offers its Tools
// itself, and a profile with no PickSources declares the two.
// [CONTRACT] this one rule says where the two tools are and how a Segment and a page name them, so no text tells a model of a call it cannot make.
func readsThroughCall(spec profile.AgentProfile) bool {
	return spec.ReadBack == nil && len(spec.PickSources) > 0
}

// spillPages is a ReadBack whose Tools a PickSource supplies: to the core it
// only gives the page size.
type spillPages struct{ core.ReadBack }

// Tools implements core.ToolSource. It supplies none.
func (spillPages) Tools(context.Context) ([]models.Tool, error) { return nil, nil }

// readBackOptions installs readBack, the ReadBack of a Session of spec, with
// its Tools declared or behind call.
func readBackOptions(spec profile.AgentProfile, readBack core.ReadBack) []core.SessionOption {
	if !readsThroughCall(spec) {
		return []core.SessionOption{core.WithReadBack(readBack)}
	}
	return []core.SessionOption{core.WithPickSource(readBack), core.WithReadBack(spillPages{readBack})}
}

// agentReadBack offers read_result and read_segment from the start to a Session
// whose Agent has a tool, its own, a source's or a ToolSet's, so the tool
// list does not change on the first spill or the first compaction. An Agent
// with no tools gets them once a Segment exists.
type agentReadBack struct {
	compaction.ReadBack

	hasTools bool
}

// Tools implements core.ToolSource.
func (a agentReadBack) Tools(ctx context.Context) ([]models.Tool, error) {
	if !a.hasTools && !a.hasSegments() {
		return nil, nil
	}
	return a.ReadBack.Tools(ctx)
}

func (a agentReadBack) hasSegments() bool {
	lister, ok := a.Originals.(interface{ Segments() []core.Segment })
	return ok && len(lister.Segments()) > 0
}

type sessionIDKey struct{}

// SessionIDFromContext returns the SessionID that a Runner's ToolSource call
// is resolving tools for, or "" outside a Session context (such as an Agent's
// default tool listing).
func SessionIDFromContext(ctx context.Context) models.SessionID {
	id, _ := ctx.Value(sessionIDKey{}).(models.SessionID)
	return id
}

// pickedTools is the ToolSource of the Tools behind call: those of the
// profile's PickSources, under the same cap and switches.
type pickedTools struct{ *sessionTools }

// Tools implements core.ToolSource.
func (t pickedTools) Tools(ctx context.Context) ([]models.Tool, error) {
	return toolsOf(t.offered(ctx, nil, t.spec.PickSources))
}

// Tools implements core.ToolSource.
func (t *sessionTools) Tools(ctx context.Context) ([]models.Tool, error) {
	return toolsOf(t.offered(ctx, t.spec.Tools, t.spec.ToolSources))
}

// all is every Tool of the Agent that is not of a ToolSet: its own, and those
// of its ToolSources and PickSources.
func (t *sessionTools) all(ctx context.Context) ([]offeredTool, error) {
	return t.offered(ctx, t.spec.Tools, slices.Concat(t.spec.ToolSources, t.spec.PickSources))
}

// offeredTool is a Tool the Session is offered, with its Spec.
type offeredTool struct {
	tool models.Tool
	spec models.ToolSpec
}

// toolsOf are the Tools of offered, or err.
func toolsOf(offered []offeredTool, err error) ([]models.Tool, error) {
	if err != nil {
		return nil, err
	}
	tools := make([]models.Tool, len(offered))
	for i, o := range offered {
		tools[i] = o.tool
	}
	return tools, nil
}

// offered is static and the Tools of sources that the Session is offered, in ID
// order.
func (t *sessionTools) offered(ctx context.Context, static []models.Tool, sources []core.ToolSource) ([]offeredTool, error) {
	if t.session != nil {
		ctx = context.WithValue(ctx, sessionIDKey{}, models.SessionID(t.session.ID()))
	}
	tools, err := t.offer(nil, static)
	if err != nil {
		return nil, err
	}
	for _, source := range sources {
		supplied, err := source.Tools(ctx)
		if err != nil {
			return nil, err
		}
		tools, err = t.offer(tools, supplied)
		if err != nil {
			return nil, err
		}
	}
	slices.SortFunc(tools, func(a, b offeredTool) int { return cmp.Compare(a.spec.ID, b.spec.ID) })
	return tools, nil
}

// offer appends to tools the Tools of list that are within the Agent's
// MaxEffect and active for the Session.
func (t *sessionTools) offer(tools []offeredTool, list []models.Tool) ([]offeredTool, error) {
	for _, tool := range list {
		toolSpec, err := specOf(tool)
		if err != nil {
			return nil, err
		}
		if t.allowed(toolSpec) && t.active(toolSpec.ID) {
			tools = append(tools, offeredTool{tool, toolSpec})
		}
	}
	return tools, nil
}

// specOf reads a Tool's Spec, and a panic in it is an extension failure.
// [LIVENESS] a Tool of the Agent that panics in Spec fails the call that lists it, as it fails a Session's, and does not reach net/http's recover.
func specOf(tool models.Tool) (spec models.ToolSpec, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = models.ErrorOf(models.CodeExtensionFailure, "host: a Tool's Spec panicked")
		}
	}()
	return tool.Spec(), nil
}

// allowed reports whether a Tool is within the Agent's MaxEffect.
func (t *sessionTools) allowed(tool models.ToolSpec) bool {
	return t.spec.MaxEffect == models.ToolEffectUnspecified || tool.Effect.Within(t.spec.MaxEffect)
}

// active reports whether the Session has not switched the Tool id off.
func (t *sessionTools) active(id string) bool {
	if t.session == nil {
		return true
	}
	value, _ := t.session.Get(metaToolPrefix + id)
	return value != toolInactive
}
