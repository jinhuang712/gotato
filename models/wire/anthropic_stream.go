package wire

import (
	"cmp"
	"strings"

	"github.com/jinhuang712/gotato/models"
)

type anthropicUsage struct {
	InputTokens              uint64 `json:"input_tokens"`
	OutputTokens             uint64 `json:"output_tokens"`
	CacheCreationInputTokens uint64 `json:"cache_creation_input_tokens"`
	CacheReadInputTokens     uint64 `json:"cache_read_input_tokens"`
}

type anthropicEvent struct {
	Type    string `json:"type"`
	Index   int    `json:"index"`
	Message *struct {
		Model string         `json:"model"`
		Usage anthropicUsage `json:"usage"`
	} `json:"message"`
	ContentBlock *struct {
		Type      string `json:"type"`
		ID        string `json:"id"`
		Name      string `json:"name"`
		Text      string `json:"text"`
		Thinking  string `json:"thinking"`
		Signature string `json:"signature"`
		Data      string `json:"data"`
	} `json:"content_block"`
	Delta *struct {
		Type        string `json:"type"`
		Text        string `json:"text"`
		PartialJSON string `json:"partial_json"`
		Thinking    string `json:"thinking"`
		Signature   string `json:"signature"`
		StopReason  string `json:"stop_reason"`
	} `json:"delta"`
	Usage *anthropicUsage `json:"usage"`
	Error *providerError  `json:"error"`
}

type anthropicBlockState struct {
	kind      string
	id        string
	name      string
	input     strings.Builder
	thinking  strings.Builder
	signature string
	data      string
}

// anthropicDecoder reads the reply of one Anthropic Messages attempt.
type anthropicDecoder struct {
	replyEvents

	// thinking is the phase of the thinking text the request asked for.
	thinking models.TextPhase
	blocks   map[int]*anthropicBlockState
	counts   anthropicUsage
	stop     models.StopReason
}

func newAnthropicDecoder(names toolNames, thinking models.TextPhase) *anthropicDecoder {
	return &anthropicDecoder{names: names, thinking: thinking, blocks: make(map[int]*anthropicBlockState)}
}

// Decode reads one event. A body that ends before message_stop is handed back
// to the stream loop as an interruption.
func (d *anthropicDecoder) Decode(event SSEEvent) ([]models.ModelEvent, bool, error) {
	if event.End || event.Data == "" {
		return d.take(nil)
	}
	var parsed anthropicEvent
	if err := readEvent(event.Data, &parsed); err != nil {
		return d.take(err)
	}
	return d.take(d.process(parsed))
}

// process applies one decoded SSE event to the stream's state, adding the
// ModelEvents it yields.
func (d *anthropicDecoder) process(event anthropicEvent) error {
	switch event.Type {
	case "message_start":
		if event.Message != nil {
			d.counts = event.Message.Usage
			d.model = event.Message.Model
		}
	case "content_block_start":
		d.startBlock(event)
	case "content_block_delta":
		d.blockDelta(event)
	case "content_block_stop":
		block := d.blocks[event.Index]
		if block == nil {
			return nil
		}
		delete(d.blocks, event.Index)
		d.finishBlock(block)
	case "message_delta":
		return d.messageDelta(event)
	case "message_stop":
		d.complete()
	case "error":
		if event.Error == nil {
			event.Error = &providerError{}
		}
		return event.Error.during("Anthropic Messages stream error")
	}
	return nil
}

// startBlock opens a content block: a text or thinking block may carry its
// first characters already, and a tool_use block names the call it begins.
func (d *anthropicDecoder) startBlock(event anthropicEvent) {
	if event.ContentBlock == nil {
		return
	}
	block := &anthropicBlockState{kind: event.ContentBlock.Type, id: event.ContentBlock.ID, name: event.ContentBlock.Name,
		signature: event.ContentBlock.Signature, data: event.ContentBlock.Data}
	d.blocks[event.Index] = block
	switch block.kind {
	case "text":
		d.text(event.ContentBlock.Text, "")
	case "thinking":
		block.thinking.WriteString(event.ContentBlock.Thinking)
		d.reasoning(event.ContentBlock.Thinking, d.thinking)
	case "tool_use":
		d.opened(block.id, block.name)
	}
}

// blockDelta adds a delta to its open block: text and thinking go out as they
// arrive, tool input and the signature are kept until the block stops.
func (d *anthropicDecoder) blockDelta(event anthropicEvent) {
	block := d.blocks[event.Index]
	if block == nil || event.Delta == nil {
		return
	}
	switch event.Delta.Type {
	case "text_delta":
		d.text(event.Delta.Text, "")
	case "input_json_delta":
		block.input.WriteString(event.Delta.PartialJSON)
	case "thinking_delta":
		block.thinking.WriteString(event.Delta.Thinking)
		d.reasoning(event.Delta.Thinking, d.thinking)
	case "signature_delta":
		block.signature += event.Delta.Signature
	}
}

// messageDelta records the stop reason and the usage the message ends with.
func (d *anthropicDecoder) messageDelta(event anthropicEvent) error {
	if event.Delta != nil && event.Delta.StopReason == "model_context_window_exceeded" {
		// The window ran out during the reply. That is an overflow, not
		// an output limit: a continuation would ask the model again on
		// a full window. The text received stays as a cut-off reply.
		return Failure{Message: "the context window was exceeded during the reply", Code: event.Delta.StopReason}
	}
	if event.Delta != nil && event.Delta.StopReason != "" {
		stop, ok := anthropicStopReason(event.Delta.StopReason)
		if !ok {
			return protocolFailure("Anthropic stream ended with the unknown stop_reason %q", event.Delta.StopReason)
		}
		d.stop = stop
	}
	if event.Usage != nil {
		d.counts = event.Usage.over(d.counts)
	}
	return nil
}

// complete ends the reply with its Usage and Done events.
func (d *anthropicDecoder) complete() {
	d.used(d.counts.usage())
	d.done(d.stop)
}

// finishBlock adds what a block says once it is whole.
func (d *anthropicDecoder) finishBlock(block *anthropicBlockState) {
	switch block.kind {
	case "tool_use":
		d.call(block.id, block.name, block.input.String(), nil)
	case "thinking":
		d.signed(artifactJSON(anthropicBlock{"type": "thinking", "thinking": block.thinking.String(), "signature": block.signature}))
	case "redacted_thinking":
		d.signed(artifactJSON(anthropicBlock{"type": "redacted_thinking", "data": block.data}))
	}
}

// over is the cumulative counts of a message_delta, with those it leaves out
// from base, the counts before it.
func (u anthropicUsage) over(base anthropicUsage) anthropicUsage {
	return anthropicUsage{
		InputTokens:              cmp.Or(u.InputTokens, base.InputTokens),
		OutputTokens:             cmp.Or(u.OutputTokens, base.OutputTokens),
		CacheCreationInputTokens: cmp.Or(u.CacheCreationInputTokens, base.CacheCreationInputTokens),
		CacheReadInputTokens:     cmp.Or(u.CacheReadInputTokens, base.CacheReadInputTokens),
	}
}

// usage converts the provider's counts: it reports uncached input apart from
// cache reads and writes, and models.Usage counts all of them as input.
func (u anthropicUsage) usage() models.Usage {
	input := u.InputTokens + u.CacheReadInputTokens + u.CacheCreationInputTokens
	return models.Usage{
		InputTokens:      input,
		OutputTokens:     u.OutputTokens,
		TotalTokens:      input + u.OutputTokens,
		CacheReadTokens:  u.CacheReadInputTokens,
		CacheWriteTokens: u.CacheCreationInputTokens,
	}
}

// anthropicStopReason maps a stop_reason; ok is false for one it does not
// know, which fails the stream rather than ending the Turn cleanly.
func anthropicStopReason(reason string) (stop models.StopReason, ok bool) {
	switch reason {
	case "tool_use":
		return models.StopReasonToolCalls, true
	case "max_tokens":
		return models.StopReasonMaxTokens, true
	case "refusal":
		return models.StopReasonError, true
	case "end_turn", "stop_sequence":
		return models.StopReasonEndTurn, true
	}
	return "", false
}
