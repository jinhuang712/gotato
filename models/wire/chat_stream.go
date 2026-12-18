package wire

import (
	"cmp"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/jinhuang712/gotato/models"
)

// chatDecoder reads the reply of one Chat Completions attempt.
type chatDecoder struct {
	nameMap map[string]string
	// calls are the Tool calls in the order they first appeared; byIndex
	// is the call each provider index names now, and last the call the
	// latest delta added to.
	calls    []*chatCall
	byIndex  map[int]*chatCall
	last     *chatCall
	queue    []models.ModelEvent
	finish   models.StopReason
	usage    models.Usage
	model    string
	finished bool
}

func newChatDecoder(names map[string]string) *chatDecoder {
	return &chatDecoder{nameMap: names, byIndex: make(map[int]*chatCall)}
}

type chatCall struct {
	id, name, arguments string
	// extra is the call's extra_content, from whichever delta carried it.
	extra json.RawMessage
	// opened records that the call's ToolCallOpened was queued.
	opened bool
}

type chatChunk struct {
	// Model is the model that answered, which a proxy with fallbacks may
	// have chosen over the requested one.
	Model string `json:"model"`
	// Error is an error the provider sent in the middle of the stream, as
	// {"error": {...}} in place of a chunk.
	Error *struct {
		Message string          `json:"message"`
		Code    json.RawMessage `json:"code"`
		Type    string          `json:"type"`
	} `json:"error"`
	Choices []chatChoice `json:"choices"`
	Usage   *chatUsage   `json:"usage"`
}

// chatChoice is one choice of a chunk.
type chatChoice struct {
	Delta struct {
		Content          string              `json:"content"`
		ReasoningContent string              `json:"reasoning_content"`
		Reasoning        string              `json:"reasoning"`
		ToolCalls        []chatToolCallDelta `json:"tool_calls"`
	} `json:"delta"`
	FinishReason *string `json:"finish_reason"`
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

// Decode reads one chunk. A stream that ends with no finish_reason is handed
// back to the stream loop as an ordinary interruption, so its error has no
// "ended before completion" text: the end of a chat reply is not one event (a
// provider may omit [DONE] after a finish_reason), so there is no single
// missing event to name, as the other two APIs name theirs.
func (s *chatDecoder) Decode(event SSEEvent) ([]models.ModelEvent, bool, error) {
	err := s.decode(event)
	out := s.queue
	s.queue = nil
	return out, s.finished, err
}

func (s *chatDecoder) decode(event SSEEvent) error {
	if event.End {
		// A provider that omits [DONE] after a finish_reason still completed
		// the response.
		if s.finish != "" {
			s.finishStream()
		}
		return nil
	}
	data := event.Data
	if data == "[DONE]" {
		s.finishStream()
		return nil
	}
	if data == "" {
		return nil
	}
	var chunk chatChunk
	if err := json.Unmarshal([]byte(data), &chunk); err != nil {
		return fmt.Errorf("model: invalid SSE chunk: %w", err)
	}
	if chunk.Error != nil {
		// An error is not an interruption: it is not sent again as a cut
		// stream is, and an overflow is reported as one.
		s.finished = true
		message := chunk.Error.Message
		if message == "" {
			message = chunk.Error.Type
		}
		return Failure{Message: "Chat Completions stream error: " + message, Code: errorCode(chunk.Error.Code), Type: chunk.Error.Type}
	}
	if err := s.processChunk(chunk); err != nil {
		s.finished = true
		return err
	}
	return nil
}

func (s *chatDecoder) processChunk(chunk chatChunk) error {
	if chunk.Model != "" {
		s.model = chunk.Model
	}
	if chunk.Usage != nil {
		s.addUsage(chunk.Usage)
	}
	for _, choice := range chunk.Choices {
		if err := s.processChoice(choice); err != nil {
			return err
		}
	}
	return nil
}

// addUsage records a chunk's usage and queues it.
func (s *chatDecoder) addUsage(usage *chatUsage) {
	s.usage = models.Usage{InputTokens: usage.PromptTokens, OutputTokens: usage.CompletionTokens, TotalTokens: usage.TotalTokens}
	cached := max(usage.PromptCacheHitTokens, usage.CacheReadInputTokens)
	if d := usage.PromptTokensDetails; d != nil && d.CachedTokens > cached {
		cached = d.CachedTokens
	}
	s.usage.CacheReadTokens = min(cached, s.usage.InputTokens)
	s.usage.CacheWriteTokens = min(usage.CacheCreationInputTokens, s.usage.InputTokens-s.usage.CacheReadTokens)
	s.queue = append(s.queue, models.ModelEvent{Kind: models.ModelEventKindUsage, Usage: s.usage})
}

// processChoice queues a choice's reasoning and text, adds its Tool call
// pieces and records its finish_reason.
func (s *chatDecoder) processChoice(choice chatChoice) error {
	if reasoning := cmp.Or(choice.Delta.ReasoningContent, choice.Delta.Reasoning); reasoning != "" {
		s.queue = append(s.queue, models.ModelEvent{Kind: models.ModelEventKindReasoningDelta, Text: reasoning})
	}
	if choice.Delta.Content != "" {
		s.queue = append(s.queue, models.ModelEvent{Kind: models.ModelEventKindTextDelta, Text: choice.Delta.Content})
	}
	for _, delta := range choice.Delta.ToolCalls {
		s.addToolCallDelta(delta)
	}
	if choice.FinishReason != nil && *choice.FinishReason != "" {
		stop, ok := chatStopReason(*choice.FinishReason)
		if !ok {
			return protocolFailure("Chat Completions stream ended with the unknown finish_reason %q", *choice.FinishReason)
		}
		s.finish = stop
	}
	return nil
}

// addToolCallDelta adds one piece to the Tool call it belongs to.
func (s *chatDecoder) addToolCallDelta(delta chatToolCallDelta) {
	call := s.callFor(delta.Index, delta.ID)
	if delta.ID != "" {
		call.id = delta.ID
	}
	if delta.Function.Name != "" {
		call.name += delta.Function.Name
	}
	call.arguments += delta.Function.Arguments
	if isJSONObject(delta.ExtraContent) {
		call.extra = delta.ExtraContent
	}
	if !call.opened && call.id != "" && call.name != "" {
		call.opened = true
		s.queue = append(s.queue, toolCallOpened(s.nameMap, call.id, call.name))
	}
}

// callFor returns the Tool call a delta adds to. The chat API names each
// call by its index, and sends its ID once, in its first delta. Gemini's chat
// API sends parallel calls whole, each with its own ID, but without an
// index, with a null one, or all at index 0. So a delta that names an ID
// other than the one its index holds starts a new call, and a delta without
// an index adds to the last call.
func (s *chatDecoder) callFor(index *int, id string) *chatCall {
	call := s.last
	if index != nil {
		call = s.byIndex[*index]
	}
	if call == nil || (id != "" && call.id != "" && id != call.id) {
		call = &chatCall{}
		s.calls = append(s.calls, call)
		if index != nil {
			s.byIndex[*index] = call
		}
	}
	s.last = call
	return call
}

// [LIMITATION] a tool call's arguments are emitted whole once complete, never as partial JSON, because the Session runs a call only on complete arguments.
func (s *chatDecoder) finishStream() {
	for _, call := range s.calls {
		name := call.name
		if original, ok := s.nameMap[name]; ok {
			name = original
		}
		// A provider may stream a call that takes no arguments with empty
		// arguments. Core accepts only JSON, so the call would fail as invalid
		// arguments; the Responses and Anthropic adapters send {} too.
		arguments := call.arguments
		if strings.TrimSpace(arguments) == "" {
			arguments = "{}"
		}
		s.queue = append(s.queue, models.ModelEvent{Kind: models.ModelEventKindToolCall, ToolCall: &models.ToolCall{ID: models.ToolCallID(call.id), ToolID: name, Arguments: []byte(arguments), Signature: call.extra}})
	}
	if s.finish == "" {
		s.finish = models.StopReasonEndTurn
	}
	s.queue = append(s.queue, models.ModelEvent{Kind: models.ModelEventKindDone, StopReason: s.finish, Usage: s.usage, Model: s.model})
	s.finished = true
}

// chatStopReason maps a finish_reason; ok is false for one it does not know
// (DeepSeek's insufficient_system_resource, say), which fails the stream
// rather than ending the Turn cleanly with a cut-off answer.
func chatStopReason(reason string) (stop models.StopReason, ok bool) {
	switch reason {
	case "tool_calls", "function_call":
		return models.StopReasonToolCalls, true
	case "length":
		return models.StopReasonMaxTokens, true
	case "content_filter":
		return models.StopReasonError, true
	case "stop", "":
		return models.StopReasonEndTurn, true
	}
	return "", false
}
