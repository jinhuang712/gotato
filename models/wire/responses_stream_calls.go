package wire

import (
	"sort"

	"github.com/jinhuang712/gotato/models"
)

type responsesCall struct {
	id        string
	callID    string
	name      string
	arguments string
	// argumentsDone records that the arguments arrived whole, through
	// response.function_call_arguments.done or response.output_item.done.
	argumentsDone bool
	// opened and emitted record that the call's ToolCallOpened and ToolCall
	// events were queued.
	opened, emitted bool
}

// openResponsesCall queues the ToolCallOpened of the call at an output index,
// once its name and its call_id are known.
func (s *responsesDecoder) openResponsesCall(index int) {
	call := s.calls[index]
	if call == nil || call.opened || call.name == "" || call.callID == "" {
		return
	}
	call.opened = true
	s.queue = append(s.queue, toolCallOpened(s.nameMap, call.callID, call.name))
}

// responsesCallAt returns the call at an output index, starting one if there is none.
func (s *responsesDecoder) responsesCallAt(index int) *responsesCall {
	call := s.calls[index]
	if call == nil {
		call = &responsesCall{}
		s.calls[index] = call
	}
	return call
}

func (s *responsesDecoder) ensureResponsesCall(index int, item *responsesOutputItem) {
	if item.Type != "function_call" {
		return
	}
	call := s.calls[index]
	if call == nil {
		call = &responsesCall{}
		s.calls[index] = call
	}
	if item.ID != "" {
		call.id = item.ID
	}
	if item.CallID != "" {
		call.callID = item.CallID
	}
	if item.Name != "" {
		call.name = item.Name
	}
	if item.Arguments != "" {
		call.arguments = item.Arguments
	}
}

// emitResponsesCall queues a call's ToolCall event. It returns false when the
// call cannot be delivered because it has no name or no call_id yet.
func (s *responsesDecoder) emitResponsesCall(index int) bool {
	call := s.calls[index]
	if call == nil || call.emitted {
		return true
	}
	name := call.name
	if original, ok := s.nameMap[name]; ok {
		name = original
	}
	// Validate before marking emitted: a call that cannot be delivered must
	// not make finishResponsesResponse report StopReasonToolCalls.
	if name == "" || call.callID == "" {
		return false
	}
	call.emitted = true
	arguments := call.arguments
	if arguments == "" {
		arguments = "{}"
	}
	// The call ID is the one the Session and its Tool Result use. The
	// provider's item ID is adapter-owned, so it travels as the Signature.
	toolCall := &models.ToolCall{ID: models.ToolCallID(call.callID), ToolID: name, Arguments: []byte(arguments)}
	if call.id != "" {
		toolCall.Signature = []byte(call.id)
	}
	// [LIMITATION] a tool call's arguments are emitted whole once complete, never as partial JSON, because the Session runs a call only on complete arguments.
	s.queue = append(s.queue, models.ModelEvent{Kind: models.ModelEventKindToolCall, ToolCall: toolCall})
	return true
}

// emitResponsesCalls queues the calls not yet delivered, in output order. It
// fails the stream and returns false at a call it cannot deliver.
func (s *responsesDecoder) emitResponsesCalls(stop models.StopReason) bool {
	indices := make([]int, 0, len(s.calls))
	for index := range s.calls {
		indices = append(indices, index)
	}
	sort.Ints(indices)
	for _, index := range indices {
		// A call that the output limit cut off has incomplete arguments, so
		// it is not delivered.
		if stop == models.StopReasonMaxTokens && !s.calls[index].argumentsDone {
			continue
		}
		if !s.emitResponsesCall(index) {
			// The model asked for a tool the stream cannot name. Ending
			// the Turn as a final answer would hide that.
			s.finishWithError(protocolFailure("Responses function call at output index %d has no name or call_id", index))
			return false
		}
	}
	return true
}

// toolCallsStop is the stop of a response with its calls delivered.
func (s *responsesDecoder) toolCallsStop(stop models.StopReason) models.StopReason {
	// Delivered calls make the stop StopReasonToolCalls, unless the output limit
	// cut the response off: StopReasonMaxTokens stays, so the agent learns it.
	for _, call := range s.calls {
		if call.emitted && stop != models.StopReasonMaxTokens {
			stop = models.StopReasonToolCalls
			break
		}
	}
	return stop
}
