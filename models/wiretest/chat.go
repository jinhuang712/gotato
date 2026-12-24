package wiretest

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strconv"
)

// OpenAI Chat Completions, from
// https://developers.openai.com/api/reference/resources/chat/subresources/completions
// (the chat.completion.chunk object and stream_options.include_usage). The
// reasoning rule is DeepSeek's, whose API the Chat Completions format carries
// to other providers: a thinking-mode reply's reasoning_content is passed
// back in the tool loop.

// chatWire is one request of Chat Completions.
type chatWire struct {
	openAIWire
	chatRequest
}

type chatRequest struct {
	Model               string `json:"model"`
	Stream              bool   `json:"stream"`
	MaxTokens           int    `json:"max_tokens"`
	MaxCompletionTokens int    `json:"max_completion_tokens"`
	StreamOptions       *struct {
		IncludeUsage bool `json:"include_usage"`
	} `json:"stream_options"`
	Tools []struct {
		Type     string `json:"type"`
		Function struct {
			Name       string         `json:"name"`
			Parameters map[string]any `json:"parameters"`
		} `json:"function"`
	} `json:"tools"`
	Messages []chatMessage `json:"messages"`
}

type chatMessage struct {
	Role             string          `json:"role"`
	Content          json.RawMessage `json:"content"`
	ToolCallID       string          `json:"tool_call_id"`
	ReasoningContent string          `json:"reasoning_content"`
	ToolCalls        []struct {
		ID string `json:"id"`
	} `json:"tool_calls"`
}

func (*chatWire) api() string { return APIChat }

func (*chatWire) tooManyOutputTokens(asked, limit int) *apiError {
	return openAIErr(http.StatusBadRequest,
		fmt.Sprintf("max_tokens is too large: %d. This model supports at most %d completion tokens, whereas you provided %d.", asked, limit, asked),
		"max_tokens", "invalid_value")
}

func (*chatWire) tooLong(tokens, window int) *apiError {
	return openAIErr(http.StatusBadRequest,
		fmt.Sprintf("This model's maximum context length is %d tokens. However, your messages resulted in %d tokens. Please reduce the length of the messages.", window, tokens),
		"messages", "context_length_exceeded")
}

func chatContentText(raw json.RawMessage) string {
	var s string
	_ = json.Unmarshal(raw, &s)
	return s
}

func (c *chatWire) parse(request *Request) (*parsed, *apiError) {
	if err := json.Unmarshal(request.Body, &c.chatRequest); err != nil {
		return nil, c.invalid("We could not parse the JSON body of your request.")
	}
	if len(c.Messages) == 0 {
		return nil, openAIErr(http.StatusBadRequest, "Invalid 'messages': empty array. "+
			"Expected an array with minimum length 1, but got an empty array instead.", "messages", "empty_array")
	}
	p := &parsed{model: c.Model, stream: c.Stream, maxOutput: max(c.MaxTokens, c.MaxCompletionTokens)}
	for _, t := range c.Tools {
		if t.Type == "function" {
			p.tools = append(p.tools, toolDef{name: t.Function.Name, schema: t.Function.Parameters})
		}
	}
	messages := &chatMessages{p: p, pending: map[string]bool{}}
	for i, m := range c.Messages {
		if e := messages.message(i, m); e != nil {
			return nil, e
		}
	}
	if len(messages.pending) > 0 {
		return nil, messages.unanswered("messages")
	}
	return p, nil
}

// chatMessages reads the messages of a Chat Completions request into events,
// and pairs each tool call with its tool message.
type chatMessages struct {
	p *parsed
	// pending holds the tool calls not yet answered, by id.
	pending   map[string]bool
	seenOther bool
}

// unanswered refuses the tool calls still pending, naming param.
func (r *chatMessages) unanswered(param string) *apiError {
	first := slices.Min(slices.Collect(maps.Keys(r.pending)))
	return openAIErr(http.StatusBadRequest, "An assistant message with 'tool_calls' must be followed by tool messages responding to each 'tool_call_id'. "+
		"The following tool_call_ids did not have response messages: "+first, param, "")
}

// message reads message i.
func (r *chatMessages) message(i int, m chatMessage) *apiError {
	if m.Role != "tool" && len(r.pending) > 0 {
		return r.unanswered("messages.[" + strconv.Itoa(i) + "].role")
	}
	switch m.Role {
	case "system", "developer":
		if r.seenOther {
			r.p.midSystem = append(r.p.midSystem, i)
		}
		return nil
	case "user":
		r.p.events = append(r.p.events, event{text: chatContentText(m.Content)})
	case "assistant":
		if e := r.assistant(m); e != nil {
			return e
		}
	case "tool":
		if !r.pending[m.ToolCallID] {
			return openAIErr(http.StatusBadRequest, "Invalid parameter: messages with role 'tool' must be a response to a preceding message with 'tool_calls'.",
				"messages.["+strconv.Itoa(i)+"].role", "")
		}
		delete(r.pending, m.ToolCallID)
		r.p.events = append(r.p.events, event{toolResult: true, text: chatContentText(m.Content)})
	}
	r.seenOther = true
	return nil
}

// assistant reads a message of the assistant, whose tool calls wait for their
// answers from then on.
func (r *chatMessages) assistant(m chatMessage) *apiError {
	// DeepSeek's refusal; its reasoning_content alone is no reply either.
	if chatContentText(m.Content) == "" && len(m.ToolCalls) == 0 {
		return openAIErr(http.StatusBadRequest, "Invalid assistant message: content or tool_calls must be set", "", "invalid_request_error")
	}
	for _, tc := range m.ToolCalls {
		r.pending[tc.ID] = true
	}
	return nil
}

// validateReasoning refuses a tool loop whose assistant message calls a tool
// and leaves out the reasoning_content it came with.
func (c *chatWire) validateReasoning() *apiError {
	for _, m := range slices.Backward(c.Messages) {
		if m.Role == "user" && !isRuntimeText(chatContentText(m.Content)) {
			return nil
		}
		if m.Role == "assistant" && len(m.ToolCalls) > 0 && m.ReasoningContent == "" {
			return openAIErr(http.StatusBadRequest, "The `reasoning_content` in the thinking mode must be passed back to the API.", "", "invalid_request_error")
		}
	}
	return nil
}

func (c *chatWire) stream(x *exchange, reply plan) {
	s := &chatStream{exchange: x, plan: reply, model: c.Model}
	s.chunk(map[string]any{"role": "assistant", "content": ""}, nil)
	for _, r := range chunks(reply.reasoning, reasoningChunkBytes) {
		s.chunk(map[string]any{"reasoning_content": r}, nil)
	}
	finish := "stop"
	if reply.call != nil {
		finish = "tool_calls"
	}
	if !s.content() {
		return
	}
	s.chunk(map[string]any{}, finish)
	if c.StreamOptions != nil && c.StreamOptions.IncludeUsage {
		s.usage()
	}
	s.out.event("", "[DONE]")
}

// chatStream writes one reply as Chat Completions chunks.
type chatStream struct {
	*exchange
	plan

	model string
}

// chunk writes one chunk with the delta and the finish reason.
func (s *chatStream) chunk(delta map[string]any, finish any) {
	s.out.event("", map[string]any{"id": "chatcmpl-" + s.id, "object": "chat.completion.chunk", "created": 1, "model": s.model,
		"choices": []any{map[string]any{"index": 0, "delta": delta, "finish_reason": finish}}})
}

// content writes the text or the tool call, and reports false when a
// mid-stream overflow ended the stream.
func (s *chatStream) content() bool {
	if s.call == nil {
		return s.play(textChunks, s.text, func(t string) {
			s.chunk(map[string]any{"content": t}, nil)
		}, s.overflow)
	}
	call := func(fn map[string]any, extra map[string]any) {
		tc := map[string]any{"index": 0, "function": fn}
		maps.Copy(tc, extra)
		s.chunk(map[string]any{"tool_calls": []any{tc}}, nil)
	}
	call(map[string]any{"name": s.call.name, "arguments": ""}, map[string]any{"id": "call_" + s.id, "type": "function"})
	return s.play(argsChunks, s.call.args, func(a string) {
		call(map[string]any{"arguments": a}, nil)
	}, s.overflow)
}

// overflow ends the stream with the error chunk Chat Completions sends when
// the context window runs out.
func (s *chatStream) overflow() {
	s.out.event("", map[string]any{"error": map[string]any{
		"message": "This model's maximum context length is exceeded. Please reduce the length of the messages.",
		"type":    "invalid_request_error", "param": "messages", "code": "context_length_exceeded"}})
}

// usage writes the usage chunk.
func (s *chatStream) usage() {
	s.out.event("", map[string]any{"id": "chatcmpl-" + s.id, "object": "chat.completion.chunk", "created": 1, "model": s.model,
		"choices": []any{},
		"usage": map[string]any{
			"prompt_tokens": s.input, "completion_tokens": s.output, "total_tokens": s.input + s.output,
			"prompt_tokens_details":     map[string]any{"cached_tokens": s.cached, "audio_tokens": 0},
			"completion_tokens_details": map[string]any{"reasoning_tokens": len(s.reasoning) / bytesPerToken},
		}})
}
