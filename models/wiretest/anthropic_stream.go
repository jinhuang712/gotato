package wiretest

func (a *anthropicWire) stream(x *exchange, reply plan) {
	s := &anthropicStream{exchange: x, plan: reply, wire: a}
	s.start()
	stop := "end_turn"
	if reply.call != nil {
		stop = "tool_use"
	}
	if s.content() {
		s.closeAndStop(stop)
	}
}

// anthropicStream writes one reply as Anthropic's stream events.
type anthropicStream struct {
	*exchange
	plan

	wire  *anthropicWire
	index int
}

// ev writes one event of the kind.
func (s *anthropicStream) ev(kind string, fields map[string]any) {
	fields["type"] = kind
	s.out.event(kind, fields)
}

// start writes message_start, and the thinking block when the reply reasons.
func (s *anthropicStream) start() {
	usage := map[string]any{
		"input_tokens":                s.input - s.cached,
		"cache_creation_input_tokens": 0,
		"cache_read_input_tokens":     s.cached,
		"output_tokens":               1,
	}
	s.ev("message_start", map[string]any{"message": map[string]any{
		"id": "msg_" + s.id, "type": "message", "role": "assistant", "model": s.wire.Model,
		"content": []any{}, "stop_reason": nil, "stop_sequence": nil, "usage": usage,
	}})
	if s.reasoning == "" {
		return
	}
	s.ev("content_block_start", map[string]any{"index": s.index, "content_block": map[string]any{"type": "thinking", "thinking": "", "signature": ""}})
	for _, c := range chunks(s.reasoning, reasoningChunkBytes) {
		s.ev("content_block_delta", map[string]any{"index": s.index, "delta": map[string]any{"type": "thinking_delta", "thinking": c}})
	}
	s.ev("content_block_delta", map[string]any{"index": s.index, "delta": map[string]any{"type": "signature_delta", "signature": anthropicSignature(requestPrefix(s.wire.raw), s.reasoning)}})
	s.ev("content_block_stop", map[string]any{"index": s.index})
	s.index++
}

// content writes the text block or the tool_use block, and reports false
// when a mid-stream overflow ended the stream.
func (s *anthropicStream) content() bool {
	if s.call == nil {
		s.ev("content_block_start", map[string]any{"index": s.index, "content_block": map[string]any{"type": "text", "text": ""}})
		s.ev("ping", map[string]any{})
		return s.play(textChunks, s.text, func(c string) {
			s.ev("content_block_delta", map[string]any{"index": s.index, "delta": map[string]any{"type": "text_delta", "text": c}})
		}, s.overflow)
	}
	s.ev("content_block_start", map[string]any{"index": s.index, "content_block": map[string]any{"type": "tool_use", "id": "toolu_" + s.id, "name": s.call.name, "input": map[string]any{}}})
	s.ev("content_block_delta", map[string]any{"index": s.index, "delta": map[string]any{"type": "input_json_delta", "partial_json": ""}})
	return s.play(argsChunks, s.call.args, func(c string) {
		s.ev("content_block_delta", map[string]any{"index": s.index, "delta": map[string]any{"type": "input_json_delta", "partial_json": c}})
	}, s.overflow)
}

// overflow ends the stream as Anthropic does when the context window runs
// out.
func (s *anthropicStream) overflow() {
	s.closeAndStop("model_context_window_exceeded")
}

// closeAndStop closes the open block and ends the message with the reason.
func (s *anthropicStream) closeAndStop(reason string) {
	s.ev("content_block_stop", map[string]any{"index": s.index})
	s.ev("message_delta", map[string]any{"delta": map[string]any{"stop_reason": reason, "stop_sequence": nil}, "usage": map[string]any{"output_tokens": s.output}})
	s.ev("message_stop", map[string]any{})
}
