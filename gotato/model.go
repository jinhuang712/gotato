package gotato

import "github.com/jinhuang712/gotato/core"

// ModelRequest is what the Model receives for one call: the Context a
// ContextBuilder built, with the Tools to offer.
type ModelRequest = core.ModelRequest

// CacheAnchor names where a CacheBreakpoint sits.
type CacheAnchor = core.CacheAnchor

// The places a CacheBreakpoint sits: the end of the system prompt, of the
// tool definitions, or of Messages[Index].
const (
	CacheAnchorAfterSystem  = core.CacheAnchorAfterSystem
	CacheAnchorAfterTools   = core.CacheAnchorAfterTools
	CacheAnchorAfterMessage = core.CacheAnchorAfterMessage
)

// CacheBreakpoint is one prompt-cache hint.
type CacheBreakpoint = core.CacheBreakpoint

// ModelConfig is one model, described once: what it is called, what it is,
// and how it is sampled by default.
type ModelConfig = core.ModelConfig

// ModelFacts is what a model is, as the team that runs it states it.
type ModelFacts = core.ModelFacts

// Sampling carries sampling and reasoning hints.
type Sampling = core.Sampling

// samplingOver returns s with every field it leaves unset taken from defaults: the
// Sampling a Session sends is its own WithSampling over the Model's.
func samplingOver(s, defaults core.Sampling) core.Sampling {
	if s.Temperature == nil {
		s.Temperature = defaults.Temperature
	}
	if s.MaxTokens == 0 {
		s.MaxTokens = defaults.MaxTokens
	}
	if s.ReasoningEffort == "" {
		s.ReasoningEffort = defaults.ReasoningEffort
	}
	if s.ReasoningSummary == "" {
		s.ReasoningSummary = defaults.ReasoningSummary
	}
	return s
}

// ModelEventKind says what a ModelEvent carries.
type ModelEventKind = core.ModelEventKind

// The kinds of ModelEvent. A reply is a stream of deltas and Tool calls, then
// Usage, then ModelEventKindDone.
const (
	ModelEventKindTextDelta      = core.ModelEventKindTextDelta
	ModelEventKindReasoningDelta = core.ModelEventKindReasoningDelta
	ModelEventKindReasoningDone  = core.ModelEventKindReasoningDone
	ModelEventKindToolCall       = core.ModelEventKindToolCall
	ModelEventKindUsage          = core.ModelEventKindUsage
	ModelEventKindDone           = core.ModelEventKindDone
)

// ModelEvent is one piece of a reply: a delta of text or reasoning, a Tool
// call, the Usage, or the end of the reply.
type ModelEvent = core.ModelEvent
