package wiretest

import "slices"

func (r *responsesWire) stream(x *exchange, reply plan) {
	s := &responsesStream{exchange: x, plan: reply, wire: r}
	s.ev("response.created", map[string]any{"response": s.response("in_progress", []any{})})
	s.ev("response.in_progress", map[string]any{"response": s.response("in_progress", []any{})})
	if reply.reasoning != "" {
		s.think()
	}
	if !s.answer() {
		return
	}
	completed := s.response("completed", s.items)
	completed["usage"] = s.usage()
	s.ev("response.completed", map[string]any{"response": completed})
}

// responsesStream writes one reply as the Responses API's stream events.
type responsesStream struct {
	*exchange
	plan

	wire *responsesWire
	// seq numbers the events, index the output items.
	seq, index int
	items      []any
}

// answer writes the item of the text or of the call, and reports false when a
// mid-stream overflow ended the stream.
func (s *responsesStream) answer() bool {
	if s.call == nil {
		return s.message()
	}
	return s.functionCall()
}

// ev writes one event of the kind, with its sequence number.
func (s *responsesStream) ev(kind string, fields map[string]any) {
	fields["type"] = kind
	fields["sequence_number"] = s.seq
	s.seq++
	s.out.event(kind, fields)
}

// response is the response object in the status, with no usage.
func (s *responsesStream) response(status string, output []any) map[string]any {
	return map[string]any{"id": "resp_" + s.id, "object": "response", "created_at": 1, "status": status, "model": s.wire.Model, "output": output, "usage": nil, "error": nil, "incomplete_details": nil}
}

// usage is the usage of the reply.
func (s *responsesStream) usage() map[string]any {
	return map[string]any{
		"input_tokens":          s.input,
		"input_tokens_details":  map[string]any{"cached_tokens": s.cached},
		"output_tokens":         s.output,
		"output_tokens_details": map[string]any{"reasoning_tokens": len(s.reasoning) / bytesPerToken},
		"total_tokens":          s.input + s.output,
	}
}

// think writes the reasoning item, with its encrypted content when the
// request stores it or asks for it.
func (s *responsesStream) think() {
	index := s.index
	id := "rs_" + s.id
	item := map[string]any{"id": id, "type": "reasoning", "summary": []any{}}
	s.ev("response.output_item.added", map[string]any{"output_index": index, "item": item})
	s.ev("response.reasoning_summary_part.added", map[string]any{"item_id": id, "output_index": index, "summary_index": 0, "part": map[string]any{"type": "summary_text", "text": ""}})
	for _, c := range chunks(s.reasoning, reasoningChunkBytes) {
		s.ev("response.reasoning_summary_text.delta", map[string]any{"item_id": id, "output_index": index, "summary_index": 0, "delta": c})
	}
	s.ev("response.reasoning_summary_text.done", map[string]any{"item_id": id, "output_index": index, "summary_index": 0, "text": s.reasoning})
	s.ev("response.reasoning_summary_part.done", map[string]any{"item_id": id, "output_index": index, "summary_index": 0, "part": map[string]any{"type": "summary_text", "text": s.reasoning}})
	done := map[string]any{"id": id, "type": "reasoning", "summary": []any{map[string]any{"type": "summary_text", "text": s.reasoning}}}
	if store := s.wire.Store; store == nil || *store || slices.Contains(s.wire.Include, "reasoning.encrypted_content") {
		done["encrypted_content"] = encrypted(id)
	}
	s.ev("response.output_item.done", map[string]any{"output_index": index, "item": done})
	s.items = append(s.items, done)
	s.index++
}

// overflow ends the stream as the Responses API does when the context window
// runs out: an error event, or response.failed with the flag "failed".
func (s *responsesStream) overflow() {
	msg := "Your input exceeds the context window of this model. Please adjust your input and try again."
	if s.quirks.flag(quirkOverflowMidstream, flagFailed) {
		failed := s.response("failed", s.items)
		failed["error"] = map[string]any{"code": "context_length_exceeded", "message": msg}
		s.ev("response.failed", map[string]any{"response": failed})
		return
	}
	s.ev("error", map[string]any{"code": "context_length_exceeded", "message": msg, "param": "input"})
}

// message writes the message item of the text, and reports false when a
// mid-stream overflow ended the stream.
func (s *responsesStream) message() bool {
	index := s.index
	id := "msg_" + s.id
	s.ev("response.output_item.added", map[string]any{"output_index": index, "item": map[string]any{"id": id, "type": "message", "status": "in_progress", "role": "assistant", "content": []any{}}})
	s.ev("response.content_part.added", map[string]any{"item_id": id, "output_index": index, "content_index": 0, "part": map[string]any{"type": "output_text", "text": "", "annotations": []any{}}})
	if !s.play(textChunks, s.text, func(c string) {
		s.ev("response.output_text.delta", map[string]any{"item_id": id, "output_index": index, "content_index": 0, "delta": c, "logprobs": []any{}})
	}, s.overflow) {
		return false
	}
	s.ev("response.output_text.done", map[string]any{"item_id": id, "output_index": index, "content_index": 0, "text": s.text, "logprobs": []any{}})
	part := map[string]any{"type": "output_text", "text": s.text, "annotations": []any{}}
	s.ev("response.content_part.done", map[string]any{"item_id": id, "output_index": index, "content_index": 0, "part": part})
	item := map[string]any{"id": id, "type": "message", "status": "completed", "role": "assistant", "content": []any{part}}
	s.ev("response.output_item.done", map[string]any{"output_index": index, "item": item})
	s.items = append(s.items, item)
	return true
}

// functionCall writes the function_call item, and reports false when a
// mid-stream overflow ended the stream.
func (s *responsesStream) functionCall() bool {
	index := s.index
	id := "fc_" + s.id
	if s.reasoning != "" {
		// The "r" says that the call came with a reasoning item, for
		// checkCallReasoning to read.
		id += "r"
	}
	callID := "call_" + s.id
	begun := map[string]any{"id": id, "type": "function_call", "status": "in_progress", "call_id": callID, "name": s.call.name, "arguments": ""}
	s.ev("response.output_item.added", map[string]any{"output_index": index, "item": begun})
	if !s.play(argsChunks, s.call.args, func(c string) {
		s.ev("response.function_call_arguments.delta", map[string]any{"item_id": id, "output_index": index, "delta": c})
	}, s.overflow) {
		return false
	}
	s.ev("response.function_call_arguments.done", map[string]any{"item_id": id, "output_index": index, "name": s.call.name, "arguments": s.call.args})
	item := map[string]any{"id": id, "type": "function_call", "status": "completed", "call_id": callID, "name": s.call.name, "arguments": s.call.args}
	s.ev("response.output_item.done", map[string]any{"output_index": index, "item": item})
	s.items = append(s.items, item)
	return true
}
