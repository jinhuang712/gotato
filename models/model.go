package models

import (
	"cmp"
	"time"
)

// ModelRequest is what the Model receives for one call: the Context a
// ContextBuilder built, with the Tools to offer.
type ModelRequest struct {
	SystemInstructions string     `json:"system_instructions,omitempty"`
	Messages           []Message  `json:"messages"`
	Tools              []ToolSpec `json:"tools,omitempty"`
	// Sampling is the sampling and reasoning hints of this call: the Model's
	// own defaults (ModelConfig.Sampling) overridden field by field by the
	// Session's WithSampling. A wire API maps the fields its provider takes.
	Sampling Sampling `json:"sampling,omitzero"`
	// CacheBreakpoints are provider-neutral prompt-cache hints in prefix
	// order. An adapter maps them to its provider's mechanism (for example
	// Anthropic cache_control) or ignores them when the provider caches
	// prefixes automatically. They never change the prompt content.
	CacheBreakpoints []CacheBreakpoint `json:"cache_breakpoints,omitempty"`
	// CacheKey groups the requests that share a cacheable prefix, usually one
	// value per Session, so a provider can serve them from the same prompt
	// cache. An adapter sends it the way its configuration says (a body field
	// such as prompt_cache_key, or a header) or ignores it. Like the
	// breakpoints, it never changes the prompt content or the prefix hash.
	CacheKey string `json:"cache_key,omitempty"`
}

// CacheAnchor names where a CacheBreakpoint sits.
type CacheAnchor string

const (
	// CacheAnchorAfterSystem marks the end of the system prompt.
	CacheAnchorAfterSystem CacheAnchor = "system"
	// CacheAnchorAfterTools marks the end of the tool definitions.
	CacheAnchorAfterTools CacheAnchor = "tools"
	// CacheAnchorAfterMessage marks the end of Messages[Index].
	CacheAnchorAfterMessage CacheAnchor = "message"
)

// CacheBreakpoint is one prompt-cache hint.
type CacheBreakpoint struct {
	After CacheAnchor `json:"after"`
	Index int         `json:"index,omitempty"`
}

// ModelConfig is one model, described once: what it is called, what it is,
// and how it is sampled by default.
type ModelConfig struct {
	// Name is the model's id as its provider knows it.
	Name string `json:"name,omitempty"`
	// Facts is what the model is. Nothing overrides it, and Gotato guesses
	// none of it from a name.
	Facts ModelFacts `json:"facts,omitzero"`
	// Sampling holds the model's defaults, for a caller to lay its own
	// Sampling over (Sampling.Over) before it calls. A Model sends the
	// Sampling of the request alone and fills nothing in.
	Sampling Sampling `json:"sampling,omitzero"`
}

// ModelFacts is what a model is, as the team that runs it states it. The zero
// value of every field is the cautious answer: unknown, or off.
type ModelFacts struct {
	// Window is the context window in tokens, or "unknown", written out. The
	// runtime reads it to size the ceiling that triggers compaction; an
	// unknown or unstated window leaves no ceiling.
	Window Window `json:"window,omitzero"`
	// CacheRetention is how long the provider keeps the prompt cache after a
	// request. Zero means unknown, never "no cache". The Runner reads it to
	// time how long a Session stays warm and its idle compaction, and a wire
	// API may ask the provider for that retention.
	CacheRetention time.Duration `json:"cache_retention,omitempty"`
	// PriceTierTokens is the prompt size, in tokens, past which the provider
	// charges a higher rate for the whole request; 0 means none or unknown.
	// The Runner reads it as the soft ceiling, past which a Session compacts
	// when its Run ends, and has a default for a model that states none.
	PriceTierTokens int `json:"price_tier_tokens,omitempty"`
	// RoundReasoning is set when the provider takes back only the reasoning
	// of the current Round (the replies after the last user Message). Gotato
	// then sends no earlier reasoning, and a compaction leaves it out of the
	// Messages it keeps. Left unset, every reasoning artifact goes back,
	// which a provider accepts.
	RoundReasoning bool `json:"round_reasoning,omitempty"`
	// ThinkingBinding is set when a reply's reasoning is bound to the prefix it
	// was written under, and refused under another. A compaction then leaves
	// the reasoning out of the Messages it keeps, and a wire API whose provider
	// can may ask for such reasoning to be dropped instead of refused.
	ThinkingBinding bool `json:"thinking_binding,omitempty"`
	// MidSystem is set when the model takes a system message in the middle
	// of a conversation, so a wire API that can sends a notice as one where
	// the provider's rule of placement lets it. Left unset, a notice is text
	// in a user turn, which every model takes.
	MidSystem bool `json:"mid_system,omitempty"`
	// ProgressNotes is set when the model writes notes for the person between
	// its Tool calls, apart from its text, and its provider sends them only
	// when asked. A wire API that can then asks for them, and they come as
	// reasoning with the phase TextPhaseCommentary.
	ProgressNotes bool `json:"progress_notes,omitempty"`
	// Images is set when the model takes images. Left unset, the model is
	// taken to read text alone.
	Images bool `json:"images,omitempty"`
	// ImageEdgePixels and ImagePixels are the longest edge and the most
	// pixels of an image the model reads in full; the provider shrinks a
	// larger one itself. Zero means unknown.
	ImageEdgePixels int `json:"image_edge_pixels,omitempty"`
	ImagePixels     int `json:"image_pixels,omitempty"`
}

// Sampling carries sampling and reasoning hints. A model's defaults are in
// ModelConfig.Sampling, a Session overrides them with WithSampling, and the
// result is ModelRequest.Sampling. A wire API maps the fields its provider
// supports.
type Sampling struct {
	Temperature      *float64 `json:"temperature,omitempty"`
	MaxTokens        uint32   `json:"max_tokens,omitempty"`
	ReasoningEffort  string   `json:"reasoning_effort,omitempty"`
	ReasoningSummary string   `json:"reasoning_summary,omitempty"`
}

// Over returns base with every field that s sets put over it.
func (s Sampling) Over(base Sampling) Sampling {
	return Sampling{
		Temperature:      cmp.Or(s.Temperature, base.Temperature),
		MaxTokens:        cmp.Or(s.MaxTokens, base.MaxTokens),
		ReasoningEffort:  cmp.Or(s.ReasoningEffort, base.ReasoningEffort),
		ReasoningSummary: cmp.Or(s.ReasoningSummary, base.ReasoningSummary),
	}
}

// ModelEventKind says what a ModelEvent carries.
type ModelEventKind string

// The kinds of ModelEvent. A reply is a stream of deltas and Tool calls, then
// Usage, then ModelEventKindDone. A Usage is what the reply used so far, so the
// last one of a reply holds.
const (
	ModelEventKindTextDelta      ModelEventKind = "text_delta"
	ModelEventKindReasoningDelta ModelEventKind = "reasoning_delta"
	// ModelEventKindReasoningDone carries an opaque provider reasoning artifact.
	// Core stores it with the reasoning part but never interprets it.
	ModelEventKindReasoningDone ModelEventKind = "reasoning_done"
	// ModelEventKindToolCallOpened says the model began to write a Tool call:
	// its ToolCall has the ID and the ToolID, and no Arguments yet. A Model may
	// leave it out. ModelEventKindToolCall brings the call whole.
	ModelEventKindToolCallOpened ModelEventKind = "tool_call_opened"
	// ModelEventKindToolCall brings a Tool call with its Arguments as the model
	// wrote them, which is nothing or null for some calls that take none;
	// ReplyBuilder makes those {}.
	ModelEventKindToolCall ModelEventKind = "tool_call"
	ModelEventKindUsage    ModelEventKind = "usage"
	ModelEventKindDone     ModelEventKind = "done"
)

// ModelEvent is one piece of a reply: a delta of text or reasoning, a Tool
// call, the Usage, or the end of the reply (ModelEventKindDone, with the
// StopReason). Only the fields of its Kind are set.
type ModelEvent struct {
	Kind ModelEventKind `json:"kind"`
	Text string         `json:"text,omitempty"`
	// Phase is the phase the provider gave the Text of a delta, when it gives
	// one. A text delta with a Phase and no Text gives the phase of the text
	// before it, for a provider that names it last.
	Phase             TextPhase `json:"phase,omitempty"`
	ReasoningArtifact []byte    `json:"reasoning_artifact,omitempty"`
	ToolCall          *ToolCall `json:"tool_call,omitempty"`
	Usage             Usage     `json:"usage,omitzero"`
	// StopReason is what the provider ended the reply with. Some name no reason
	// of its own for a reply that called Tools; ReplyBuilder knows, and gives
	// that reply StopReasonToolCalls.
	StopReason StopReason `json:"stop_reason,omitempty"`
	// Model is the model the provider reports answering, when it reports
	// one. Behind an endpoint that falls back to another model, it can differ
	// from the model that was requested. Any event may carry it; the last
	// one a reply's stream carries wins.
	Model string `json:"model,omitempty"`
}
