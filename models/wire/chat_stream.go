package wire

import (
	"cmp"
	"encoding/json"

	"github.com/jinhuang712/gotato/models"
)

// chatDecoder reads the reply of one Chat Completions attempt.
type chatDecoder struct {
	replyEvents

	// calls are the Tool calls in the order they first appeared; byIndex
	// is the call each provider index names now, and last the call the
	// latest delta added to.
	calls   []*chatCall
	byIndex map[int]*chatCall
	last    *chatCall
	// finish is the provider's word for why the reply ended.
	finish string
}

func newChatDecoder(names wireNames) *chatDecoder {
	return &chatDecoder{names: names, byIndex: make(map[int]*chatCall)}
}

type chatCall struct {
	id, name, arguments string
	// extra is the call's extra_content, from whichever delta carried it.
	extra json.RawMessage
	// announced records that the call was opened.
	announced bool
}

type chatChunk struct {
	// Model is the model that answered, which a proxy with fallbacks may
	// have chosen over the requested one.
	Model string `json:"model"`
	// Error is an error the provider sent in the middle of the stream, as
	// {"error": {...}} in place of a chunk.
	Error   *providerError `json:"error"`
	Choices []chatChoice   `json:"choices"`
	Usage   *chatUsage     `json:"usage"`
}

// chatChoice is one choice of a chunk.
type chatChoice struct {
	Delta struct {
		Content          string              `json:"content"`
		Refusal          string              `json:"refusal"`
		ReasoningContent string              `json:"reasoning_content"`
		Reasoning        string              `json:"reasoning"`
		ToolCalls        []chatToolCallDelta `json:"tool_calls"`
	} `json:"delta"`
	// FinishReason is empty, or null, until the reply ends.
	FinishReason string `json:"finish_reason"`
}

// chatToolCallDelta is one piece of a Tool call in a choice's delta.
type chatToolCallDelta struct {
	Index    *int   `json:"index"`
	ID       string `json:"id"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
	ExtraContent json.RawMessage `json:"extra_content"`
}

// chatUsage is the usage a chunk reports.
type chatUsage struct {
	PromptTokens        uint64 `json:"prompt_tokens"`
	CompletionTokens    uint64 `json:"completion_tokens"`
	TotalTokens         uint64 `json:"total_tokens"`
	PromptTokensDetails *struct {
		CachedTokens uint64 `json:"cached_tokens"`
	} `json:"prompt_tokens_details,omitempty"`
	// PromptCacheHitTokens is DeepSeek's name for cached prompt tokens.
	PromptCacheHitTokens uint64 `json:"prompt_cache_hit_tokens,omitempty"`
	// CacheReadInputTokens and CacheCreationInputTokens are Anthropic's
	// names, passed through by a proxy in front of an Anthropic model.
	CacheReadInputTokens     uint64 `json:"cache_read_input_tokens,omitempty"`
	CacheCreationInputTokens uint64 `json:"cache_creation_input_tokens,omitempty"`
}

// Decode reads one chunk. A body that ends with no finish_reason is handed
// back to the stream loop as an interruption; one that ends after it is
// complete, since a provider may omit [DONE].
func (d *chatDecoder) Decode(event SSEEvent) ([]models.ModelEvent, bool, error) {
	if event.Data == "[DONE]" || event.End && d.finish != "" {
		return d.take(d.complete())
	}
	if event.End || event.Data == "" {
		return d.take(nil)
	}
	var chunk chatChunk
	if err := readEvent(event.Data, &chunk); err != nil {
		return d.take(err)
	}
	return d.take(d.process(chunk))
}

func (d *chatDecoder) process(chunk chatChunk) error {
	d.model = cmp.Or(chunk.Model, d.model)
	if chunk.Usage != nil {
		d.used(chunk.Usage.usage())
	}
	if chunk.Error != nil {
		return chunk.Error.during("Chat Completions stream error")
	}
	for _, choice := range chunk.Choices {
		d.choice(choice)
	}
	return nil
}

// usage counts the cached tokens under whichever of its names the server used.
func (u chatUsage) usage() models.Usage {
	cached := max(u.PromptCacheHitTokens, u.CacheReadInputTokens)
	if u.PromptTokensDetails != nil {
		cached = max(cached, u.PromptTokensDetails.CachedTokens)
	}
	return models.Usage{
		InputTokens:      u.PromptTokens,
		OutputTokens:     u.CompletionTokens,
		TotalTokens:      u.TotalTokens,
		CacheReadTokens:  cached,
		CacheWriteTokens: u.CacheCreationInputTokens,
	}
}

// choice adds a choice's reasoning, text and pieces of Tool calls, and records
// its finish_reason. A refusal is what the model answered.
func (d *chatDecoder) choice(choice chatChoice) {
	d.reasoning(cmp.Or(choice.Delta.ReasoningContent, choice.Delta.Reasoning), "")
	d.text(choice.Delta.Content, "")
	d.text(choice.Delta.Refusal, "")
	for _, delta := range choice.Delta.ToolCalls {
		d.toolCallDelta(delta)
	}
	d.finish = cmp.Or(choice.FinishReason, d.finish)
}

// toolCallDelta adds one piece to the Tool call it belongs to.
func (d *chatDecoder) toolCallDelta(delta chatToolCallDelta) {
	call := d.callFor(delta.Index, delta.ID)
	if delta.ID != "" {
		call.id = delta.ID
	}
	call.name += delta.Function.Name
	call.arguments += delta.Function.Arguments
	if isJSONObject(delta.ExtraContent) {
		call.extra = delta.ExtraContent
	}
	if !call.announced && call.id != "" && call.name != "" {
		call.announced = true
		d.opened(call.id, call.name)
	}
}

// callFor returns the Tool call a delta adds to. The chat API names each
// call by its index, and sends its ID once, in its first delta. Gemini's chat
// API sends parallel calls whole, each with its own ID, but without an
// index, with a null one, or all at index 0. So a delta that names an ID
// other than the one its index holds starts a new call, and a delta without
// an index adds to the last call.
func (d *chatDecoder) callFor(index *int, id string) *chatCall {
	call := d.last
	if index != nil {
		call = d.byIndex[*index]
	}
	if call == nil || (id != "" && call.id != "" && id != call.id) {
		call = &chatCall{}
		d.calls = append(d.calls, call)
		if index != nil {
			d.byIndex[*index] = call
		}
	}
	d.last = call
	return call
}

func (d *chatDecoder) complete() error {
	stop, err := chatStops.read(d.finish)
	if err != nil {
		return err
	}
	for _, call := range d.calls {
		told, err := isTold(call.id, call.name, stop)
		if err != nil {
			return err
		}
		if told {
			d.call(call.id, call.name, call.arguments, call.extra)
		}
	}
	d.done(stop)
	return nil
}

// chatStops are the finish_reasons of a whole reply.
var chatStops = stopWords{api: "Chat Completions", whole: map[string]models.StopReason{
	"stop":          models.StopReasonEndTurn,
	"tool_calls":    models.StopReasonToolCalls,
	"function_call": models.StopReasonToolCalls,
	"length":        models.StopReasonMaxTokens,
}}
