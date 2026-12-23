package wire

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jinhuang712/gotato/models"
)

// responsesDecoder reads the reply of one Responses attempt.
type responsesDecoder struct {
	nameMap  map[string]string
	calls    map[int]*responsesCall
	texts    responsesTexts
	queue    []models.ModelEvent
	model    string
	finished bool
	terminal error
}

func newResponsesDecoder(names map[string]string) *responsesDecoder {
	return &responsesDecoder{nameMap: names, calls: make(map[int]*responsesCall), texts: responsesTexts{}}
}

// Decode reads one event. A body that ends before a response.completed,
// response.incomplete or response.failed is handed back to the stream loop as
// an interruption.
func (s *responsesDecoder) Decode(event SSEEvent) ([]models.ModelEvent, bool, error) {
	if !event.End && event.Data != "" && event.Data != "[DONE]" {
		var parsed responsesEvent
		if err := json.Unmarshal([]byte(event.Data), &parsed); err != nil {
			return nil, false, fmt.Errorf("model: invalid Responses SSE event: %w", err)
		}
		s.processResponsesEvent(parsed, []byte(event.Data))
	}
	out := s.queue
	s.queue = nil
	err := s.terminal
	s.terminal = nil
	return out, s.finished, err
}

func (s *responsesDecoder) processResponsesEvent(event responsesEvent, raw []byte) {
	switch event.Type {
	case "response.created", "response.in_progress":
		if event.Response != nil && event.Response.Model != "" {
			s.model = event.Response.Model
		}
	case "response.completed", "response.incomplete":
		s.finishResponsesResponse(event.Response)
	case "response.failed":
		message, code := responsesFailure(event)
		s.finishWithError(Failure{Message: "Responses response failed: " + message, Code: code})
	case "error":
		s.finishWithError(Failure{Message: "Responses stream error: " + responsesErrorMessage(event), Code: event.Code})
	default:
		s.processResponsesOutput(event, raw)
	}
}

// processResponsesOutput handles an event about one output item: its text,
// its reasoning, its call's arguments, or the item whole.
func (s *responsesDecoder) processResponsesOutput(event responsesEvent, raw []byte) {
	switch event.Type {
	case "response.output_item.added":
		if event.Item == nil {
			return
		}
		s.ensureResponsesCall(event.OutputIndex, event.Item)
		s.openResponsesCall(event.OutputIndex)
		s.texts.open(event.OutputIndex, *event.Item)
	case "response.output_text.delta", "response.refusal.delta":
		s.queue = append(s.queue, s.texts.delta(event)...)
	case "response.reasoning_summary_text.delta", "response.reasoning_text.delta":
		if event.Delta != "" {
			s.queue = append(s.queue, models.ModelEvent{Kind: models.ModelEventKindReasoningDelta, Text: event.Delta})
		}
	case "response.function_call_arguments.delta":
		call := s.responsesCallAt(event.OutputIndex)
		call.arguments += event.Delta
	case "response.function_call_arguments.done":
		call := s.responsesCallAt(event.OutputIndex)
		call.arguments = event.Arguments
		call.argumentsDone = true
	case "response.output_item.done":
		if event.Item == nil {
			return
		}
		itemRaw := responsesItemRaw(raw)
		s.finishResponsesItem(event.OutputIndex, *event.Item, itemRaw)
	}
}

// responsesFailure returns the message and the code of a response.failed event.
func responsesFailure(event responsesEvent) (message, code string) {
	message = event.Message
	if event.Response != nil && event.Response.Error != nil {
		message = event.Response.Error.Message
		if message == "" {
			message = event.Response.Error.Code
		}
		code = event.Response.Error.Code
	}
	if message == "" {
		message = "Responses response failed"
	}
	return message, code
}

// responsesErrorMessage returns the message of an error event.
func responsesErrorMessage(event responsesEvent) string {
	if event.Message != "" {
		return event.Message
	}
	if event.Code != "" {
		return event.Code
	}
	return "Responses stream error"
}

func responsesItemRaw(event []byte) []byte {
	var envelope struct {
		Item json.RawMessage `json:"item"`
	}
	if err := json.Unmarshal(event, &envelope); err != nil || len(envelope.Item) == 0 {
		return nil
	}
	return append([]byte(nil), envelope.Item...)
}

func (s *responsesDecoder) finishResponsesItem(index int, item responsesOutputItem, raw []byte) {
	if item.Type == "reasoning" {
		s.queueResponsesReasoning(item, raw)
		return
	}
	if item.Type == "message" {
		s.queue = append(s.queue, s.texts.finish(index, item)...)
		return
	}
	if item.Type != "function_call" {
		return
	}
	s.ensureResponsesCall(index, &item)
	if call := s.calls[index]; call != nil {
		call.argumentsDone = true
	}
	s.emitResponsesCall(index)
}

// queueResponsesReasoning queues a finished reasoning item as the artifact a
// later request replays: the raw item when there is one.
func (s *responsesDecoder) queueResponsesReasoning(item responsesOutputItem, raw []byte) {
	artifact, err := json.Marshal(item)
	if err == nil && len(raw) > 0 {
		artifact = append([]byte(nil), raw...)
	}
	s.queue = append(s.queue, models.ModelEvent{Kind: models.ModelEventKindReasoningDone, ReasoningArtifact: artifact})
}

func (s *responsesDecoder) finishResponsesResponse(response *responsesResponse) {
	if response == nil {
		s.finishWithError(errors.New("model: Responses completion has no response"))
		return
	}
	stop, ok := responsesStopReason(response.Status, response.IncompleteDetails)
	if !ok {
		s.finishWithError(protocolFailure("Responses response ended with the unknown status %q", response.Status))
		return
	}
	if response.Model != "" {
		s.model = response.Model
	}
	if !s.emitResponsesCalls(stop) {
		return
	}
	usage := s.queueResponsesUsage(response)
	s.queue = append(s.queue, models.ModelEvent{Kind: models.ModelEventKindDone, StopReason: s.toolCallsStop(stop), Usage: usage, Model: s.model})
	s.finished = true
}

// queueResponsesUsage queues the response's usage, when it has one, and
// returns it.
func (s *responsesDecoder) queueResponsesUsage(response *responsesResponse) models.Usage {
	var usage models.Usage
	if response.Usage != nil {
		usage = models.Usage{
			InputTokens:  response.Usage.InputTokens,
			OutputTokens: response.Usage.OutputTokens,
			TotalTokens:  response.Usage.TotalTokens,
		}
		if details := response.Usage.InputTokensDetails; details != nil {
			usage.CacheReadTokens = details.CachedTokens
			usage.CacheWriteTokens = details.CacheWriteTokens
		}
		s.queue = append(s.queue, models.ModelEvent{Kind: models.ModelEventKindUsage, Usage: usage})
	}
	return usage
}

// responsesStopReason maps a response's status; ok is false for one it does
// not know, which fails the stream.
func responsesStopReason(status string, details *struct {
	Reason string `json:"reason"`
}) (stop models.StopReason, ok bool) {
	switch status {
	case "incomplete":
		if details != nil && details.Reason == "max_output_tokens" {
			return models.StopReasonMaxTokens, true
		}
		return models.StopReasonError, true
	case "failed", "canceled", "cancelled":
		return models.StopReasonError, true
	case "", "completed":
		return models.StopReasonEndTurn, true
	}
	return "", false
}

func (s *responsesDecoder) finishWithError(err error) {
	if s.finished {
		return
	}
	s.finished = true
	s.terminal = err
}
