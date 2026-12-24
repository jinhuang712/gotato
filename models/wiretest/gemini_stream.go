package wiretest

import "encoding/json"

func (g *geminiWire) stream(x *exchange, reply plan) {
	s := &geminiStream{exchange: x, plan: reply, model: g.model}
	s.think()
	if s.content() {
		s.finishReply()
	}
}

// geminiStream writes one reply as Gemini's chunks.
type geminiStream struct {
	*exchange
	plan

	model string
}

// chunk writes one chunk of one part.
func (s *geminiStream) chunk(part map[string]any) {
	s.out.event("", map[string]any{"candidates": []any{geminiCandidate([]any{part})}, "modelVersion": s.model})
}

func geminiCandidate(parts []any) map[string]any {
	return map[string]any{"index": 0, "content": map[string]any{"role": "model", "parts": parts}}
}

// think writes the thought, signed in its last chunk.
func (s *geminiStream) think() {
	thoughts := chunks(s.reasoning, reasoningChunkBytes)
	for i, chunk := range thoughts {
		part := map[string]any{"thought": true, "text": chunk}
		if i == len(thoughts)-1 {
			part["thoughtSignature"] = geminiSig("thought", s.id)
		}
		s.chunk(part)
	}
}

// content writes the text, and reports false when a mid-stream overflow ended
// the stream. A call goes whole with the last chunk, so the quirks that act in
// the middle of its arguments act after an empty text.
func (s *geminiStream) content() bool {
	if s.call == nil {
		return s.play(textChunks, s.text, func(text string) {
			s.chunk(map[string]any{"text": text})
		}, s.overflow)
	}
	sent := false
	return s.play(argsChunks, s.call.args, func(string) {
		if !sent {
			sent = true
			s.chunk(map[string]any{"text": ""})
		}
	}, func() {
		s.chunk(s.callPart())
		s.overflow()
	})
}

// callPart is the part of the call, signed when the reply reasons.
func (s *geminiStream) callPart() map[string]any {
	call := map[string]any{"id": "gcall_" + s.id, "name": s.call.name, "args": json.RawMessage(s.call.args)}
	part := map[string]any{"functionCall": call}
	if s.reasoning != "" {
		part["thoughtSignature"] = geminiSig("call", s.id)
	}
	return part
}

// overflow ends the stream with the error Gemini sends when the context window
// runs out.
func (s *geminiStream) overflow() {
	s.out.event("", map[string]any{"error": map[string]any{
		"code":    400,
		"message": "The input token count exceeds the maximum number of tokens allowed.",
		"status":  "INVALID_ARGUMENT",
	}})
}

// finishReply writes the last chunk, with the call when there is one, the
// finish reason and the usage.
func (s *geminiStream) finishReply() {
	parts := []any{}
	if s.call != nil {
		parts = append(parts, s.callPart())
	}
	candidate := geminiCandidate(parts)
	candidate["finishReason"] = "STOP"
	s.out.event("", map[string]any{"candidates": []any{candidate}, "modelVersion": s.model, "usageMetadata": s.usage()})
}

// usage is what the reply used. Gemini counts the thoughts apart from the
// candidates, and the output of the plan holds both.
func (s *geminiStream) usage() map[string]any {
	thoughts := len(s.reasoning) / bytesPerToken
	return map[string]any{
		"promptTokenCount":        s.input,
		"cachedContentTokenCount": s.cached,
		"candidatesTokenCount":    s.output - thoughts,
		"thoughtsTokenCount":      thoughts,
		"totalTokenCount":         s.input + s.output,
	}
}
