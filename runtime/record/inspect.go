package record

import (
	"context"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/hostlink"
	"github.com/jinhuang712/gotato/models"
)

// Report is the inspectable result of building a Context without running a
// Model. Request is what the next Turn sends for the Session as committed
// right now.
//
// A Report of a live Session is built by the Session itself, with the code its
// Turns run, so it includes the ContextTransformer and MessageConverter
// Extensions, the visible Tools and the model options; host.Runner.Inspect,
// the CLI and the HTTP endpoints return that kind. A Report from
// Inspect runs the ContextBuilder alone, and leaves zero the fields that only a
// host fills.
type Report struct {
	// SessionID is filled by a host alone.
	SessionID        string `json:"session_id,omitempty"`
	Strategy         string `json:"strategy"`
	SourceMessages   int    `json:"source_messages"`
	SelectedMessages int    `json:"selected_messages"`
	// ApproxTokens is the estimated size of the request, bytes over 4: the sum
	// of Parts. A provider can count up to twice as many tokens or more, so it
	// is compared with the provider's own numbers, such as WindowTokens, only
	// after it is scaled by the count of a request.
	ApproxTokens int `json:"approx_tokens"`
	SystemBytes  int `json:"system_bytes"`
	// Parts is the request part by part, each with its estimate in tokens
	// (core.ContextPart), the parts the context_built Event of that Turn
	// carries. They tell how the request divides.
	Parts []core.ContextPart `json:"parts"`
	// PrefixHash covers the system prompt, the tools, and every Message but
	// the last, so two Reports with equal PrefixHash present an identical
	// cacheable prefix, and it equals the prefix_hash of the context_built
	// Event the Turn emits.
	PrefixHash string `json:"prefix_hash"`
	// CompactionPending says the next Run compacts the Session before its
	// first Turn, so that Turn sends a shorter request than this one. A host
	// fills it.
	CompactionPending bool `json:"compaction_pending"`
	// CompactCeilingTokens is always present: 0 means the ceiling trigger is
	// off (no window and no CeilingTokens), so the Session compacts only after
	// a refusal as too long. It, CompactSoftCeilingTokens and WindowTokens are
	// in the provider's tokens; the other two are 0 when the Session has none
	// or the model states none. A host fills all three.
	CompactCeilingTokens     int `json:"compact_ceiling_tokens"`
	CompactSoftCeilingTokens int `json:"compact_soft_ceiling_tokens"`
	WindowTokens             int `json:"window_tokens"`
	// SegmentBudgetTokens is the most the Segments together may hold before
	// the oldest are merged, in the estimated tokens of Parts, so it reads
	// beside the sum of the segment parts. It is what the policy gives now; a
	// budget a Recap suggested is on its Compaction and holds for that one
	// alone. A host fills it.
	SegmentBudgetTokens int               `json:"segment_budget_tokens"`
	Metadata            map[string]string `json:"metadata,omitempty"`
	// Compactions are the Session's compactions so far. A host fills them.
	Compactions []core.Compaction   `json:"compactions,omitempty"`
	Context     core.ModelContext   `json:"context"`
	Request     models.ModelRequest `json:"request"`
}

// reportOf describes the ContextInspection a core.Session returns from
// InspectContext.
func reportOf(inspection core.ContextInspection) Report {
	parts := estimateContext(inspection.Context, inspection.Request)
	return Report{
		Parts:            parts,
		Strategy:         inspection.Context.Metadata[hostlink.MetadataStrategy],
		SourceMessages:   inspection.SourceMessages,
		SelectedMessages: len(inspection.Context.Messages),
		ApproxTokens:     partsTotal(parts),
		SystemBytes:      len(inspection.Request.SystemInstructions),
		PrefixHash:       inspection.PrefixHash,
		Metadata:         inspection.Context.Metadata,
		Context:          inspection.Context,
		Request:          inspection.Request,
	}
}

// Inspect builds the Context for snapshot with the given visible tools and
// describes the request that would be sent. It runs builder alone: no
// Extension, no model options and no Tool catalog, so its PrefixHash equals a
// Session's only when the Session has no catalog (see core.Session.InspectContext).
func Inspect(ctx context.Context, builder core.ContextBuilder, snapshot core.ContextSnapshot, tools []models.ToolSpec) (Report, error) {
	if builder == nil {
		builder = core.FullHistoryContext()
	}
	built, err := builder.Build(ctx, snapshot)
	if err != nil {
		return Report{}, err
	}
	if built.SystemInstructions == "" {
		built.SystemInstructions = snapshot.SystemInstructions
	}
	request, prefix := assembleRequest(built, tools)
	return reportOf(core.ContextInspection{
		SourceMessages: len(snapshot.Messages),
		Context:        built,
		Request:        request,
		PrefixHash:     prefix,
	}), nil
}
