package wire

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/jinhuang712/gotato/models"
)

const (
	defaultAnthropicVersion   = "2023-06-01"
	defaultAnthropicMaxTokens = 8192
	// anthropicBindingBeta is the beta header block_binding needs; without
	// it, the provider refuses the field.
	anthropicBindingBeta = "thinking-binding-controls-2026-08-01"
	// anthropicNotesBeta is the beta header the display "updates" needs;
	// without it, the provider refuses the value.
	anthropicNotesBeta = "thinking-display-updates-2026-08-18"
	// anthropicNotesDisplay asks for the text of the notes a model writes for
	// the person between its Tool calls, and for no text of its reasoning.
	anthropicNotesDisplay = "updates"
)

// AnthropicMessages is the Anthropic Messages wire API. The zero value is the
// default. It has no body field for the cache key: it caches by cache_control.
type AnthropicMessages struct {
	// Version is the anthropic-version header. Empty is 2023-06-01. A version
	// a Connection's Headers already name is kept when Version is empty.
	Version string
	// DropMismatched asks the provider to drop a thinking block that comes back
	// under another prefix than it was written under, where it would refuse the
	// request of a model whose facts say ThinkingBinding. Set it for a provider
	// that takes the beta header this needs, as Anthropic itself does.
	DropMismatched bool
}

var _ API = AnthropicMessages{}

// Encode implements API. The model's facts steer four things: with
// RoundReasoning the reasoning of an earlier Round is left out of the history
// and a cache marker is added where the last Round started; with
// ThinkingBinding, and DropMismatched, the request asks the provider to drop a
// thinking block whose prefix changed (block_binding drop_block, with its beta
// header) instead of refusing the request; with ProgressNotes the request asks
// for the notes the model writes between its Tool calls (the thinking display
// "updates", with its beta header); and with a CacheRetention of an hour or
// more every cache_control marker asks for the one-hour ttl, which costs twice
// the input price for a cache write, where a shorter or unknown retention keeps
// the provider's default. It sends Sampling's Temperature, its MaxTokens (8192
// when unset) and its ReasoningEffort, as output_config.effort, and refuses a
// request that sets a reasoning summary. The CacheKey goes in the Connection's
// CacheKeyHeader only.
func (w AnthropicMessages) Encode(call Call) (*Request, error) {
	body, names, err := w.body(call.Model, call.Request)
	if err != nil {
		return nil, err
	}
	header := http.Header{}
	header.Set("anthropic-version", cmp.Or(w.Version, call.Header.Get("anthropic-version"), defaultAnthropicVersion))
	if betas := w.betas(call.Header.Get("anthropic-beta"), call.Model.Facts); betas != "" {
		header.Set("anthropic-beta", betas)
	}
	if call.APIKey != "" {
		header.Set("x-api-key", call.APIKey)
	}
	return &Request{Body: body, Header: header, NewDecoder: func() Decoder {
		return newAnthropicDecoder(names, anthropicThinkingPhase(call.Model.Facts))
	}}, nil
}

// asksToDrop reports whether a request for a model of facts asks the provider
// to drop the thinking it would refuse.
func (w AnthropicMessages) asksToDrop(facts models.ModelFacts) bool {
	return w.DropMismatched && facts.ThinkingBinding
}

// betas is the configured anthropic-beta list with the betas a model's facts
// need after it.
func (w AnthropicMessages) betas(configured string, facts models.ModelFacts) string {
	betas := configured
	if w.asksToDrop(facts) {
		betas = withAnthropicBeta(betas, anthropicBindingBeta)
	}
	if facts.ProgressNotes {
		betas = withAnthropicBeta(betas, anthropicNotesBeta)
	}
	return betas
}

// withAnthropicBeta is a comma-separated list of betas with beta in it.
func withAnthropicBeta(betas, beta string) string {
	if betas == "" {
		return beta
	}
	for name := range strings.SplitSeq(betas, ",") {
		if strings.TrimSpace(name) == beta {
			return betas
		}
	}
	return betas + "," + beta
}

// anthropicThinkingPhase is the phase of the thinking text a model sends: under
// the display "updates", thinking with a text is a note for the person.
func anthropicThinkingPhase(facts models.ModelFacts) models.TextPhase {
	if facts.ProgressNotes {
		return models.TextPhaseCommentary
	}
	return ""
}

// body is the JSON of a request, and the names its tools are sent with.
func (w AnthropicMessages) body(model models.ModelConfig, request models.ModelRequest) ([]byte, wireNames, error) {
	if err := refuseReasoningSummary("Anthropic Messages", request.Sampling); err != nil {
		return nil, wireNames{}, err
	}
	request, names, err := prepared(request, model.Facts, ownForms{reasoning: isAnthropicReasoning, callID: isPlainName})
	if err != nil {
		return nil, wireNames{}, err
	}
	payload := newAnthropicPayload(model, request)
	payload.Thinking = w.thinking(model.Facts)
	if payload.Tools, err = anthropicTools(request.Tools, names); err != nil {
		return nil, wireNames{}, err
	}
	ends := payload.addMessages(request.Messages, names, model.Facts)
	payload.markCache(anthropicBreakpoints(request, model.Facts), ends, anthropicCacheMarker(model.Facts.CacheRetention))

	body, err := json.Marshal(payload)
	if err != nil {
		return nil, wireNames{}, fmt.Errorf("model: encode request: %w", err)
	}
	return body, names, nil
}

// newAnthropicPayload returns a request with its settings and system
// instructions, before its thinking, its tools and its messages.
func newAnthropicPayload(model models.ModelConfig, request models.ModelRequest) anthropicRequest {
	payload := anthropicRequest{
		Model:       model.Name,
		MaxTokens:   cmp.Or(request.Sampling.MaxTokens, defaultAnthropicMaxTokens),
		Temperature: request.Sampling.Temperature,
		Stream:      true,
		Messages:    make([]anthropicMessage, 0, len(request.Messages)),
	}
	if request.Sampling.ReasoningEffort != "" {
		payload.OutputConfig = &anthropicOutputConfig{Effort: request.Sampling.ReasoningEffort}
	}
	if request.SystemInstructions != "" {
		payload.System = []anthropicBlock{{"type": "text", "text": request.SystemInstructions}}
	}
	return payload
}

// thinking is the thinking setting a model's facts need, or nil when they need
// none.
func (w AnthropicMessages) thinking(facts models.ModelFacts) *anthropicThinking {
	if !w.asksToDrop(facts) && !facts.ProgressNotes {
		return nil
	}
	thinking := &anthropicThinking{Type: "adaptive"}
	if w.asksToDrop(facts) {
		thinking.BlockBinding = &anthropicBlockBinding{PrefixMismatchBehavior: "drop_block"}
	}
	if facts.ProgressNotes {
		thinking.Display = anthropicNotesDisplay
	}
	return thinking
}

// anthropicTools encodes the tools in the order given.
func anthropicTools(specs []models.ToolSpec, names wireNames) ([]anthropicTool, error) {
	var tools []anthropicTool
	for _, spec := range specs {
		schema, err := toolSchema(spec, `{"type":"object"}`)
		if err != nil {
			return nil, err
		}
		tools = append(tools, anthropicTool{Name: names.of(spec.ID), Description: spec.Description, InputSchema: schema})
	}
	return tools, nil
}
