package wire

import (
	"encoding/json"
	"fmt"
	"sort"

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

type responsesOutputItem struct {
	Type             string             `json:"type"`
	ID               string             `json:"id"`
	CallID           string             `json:"call_id"`
	Name             string             `json:"name"`
	Arguments        responsesArguments `json:"arguments"`
	Phase            string             `json:"phase,omitempty"`
	EncryptedContent string             `json:"encrypted_content,omitempty"`
	Summary          []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"summary,omitempty"`
	Content []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content,omitempty"`
}

type responsesResponse struct {
	ID                string `json:"id"`
	Status            string `json:"status"`
	Model             string `json:"model,omitempty"`
	IncompleteDetails *struct {
		Reason string `json:"reason"`
	} `json:"incomplete_details,omitempty"`
	Usage *struct {
		InputTokens        uint64 `json:"input_tokens"`
		OutputTokens       uint64 `json:"output_tokens"`
		TotalTokens        uint64 `json:"total_tokens"`
		InputTokensDetails *struct {
			CachedTokens     uint64 `json:"cached_tokens"`
			CacheWriteTokens uint64 `json:"cache_write_tokens"`
		} `json:"input_tokens_details,omitempty"`
	} `json:"usage,omitempty"`
	Output []responsesOutputItem `json:"output,omitempty"`
	Error  *struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

type responsesEvent struct {
	Type        string               `json:"type"`
	OutputIndex int                  `json:"output_index"`
	Delta       string               `json:"delta"`
	Arguments   string               `json:"arguments"`
	Item        *responsesOutputItem `json:"item,omitempty"`
	Response    *responsesResponse   `json:"response,omitempty"`
	Code        string               `json:"code,omitempty"`
	Message     string               `json:"message,omitempty"`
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

// The phases the provider names a message item by.
const (
	responsesCommentary  = "commentary"
	responsesFinalAnswer = "final_answer"
)

// responsesPhase is the phase an item's name of it means, or empty for an item
// that names none, or one this wire does not know.
func responsesPhase(name string) models.TextPhase {
	switch name {
	case responsesCommentary:
		return models.TextPhaseCommentary
	case responsesFinalAnswer:
		return models.TextPhaseAnswer
	}
	return ""
}

// responsesTexts are the message items of one reply by output index, as far
// as they streamed.
type responsesTexts map[int]responsesMessageState

// responsesMessageState is what is known of a message item before it is
// finished: the phase it named as it began, and that some of its text came.
type responsesMessageState struct {
	phase    models.TextPhase
	streamed bool
}

// open notes the phase an item names as it begins.
func (t responsesTexts) open(index int, item responsesOutputItem) {
	t[index] = responsesMessageState{phase: responsesPhase(item.Phase)}
}

// delta is the event of a piece of an item's text.
func (t responsesTexts) delta(event responsesEvent) []models.ModelEvent {
	if event.Delta == "" {
		return nil
	}
	state := t[event.OutputIndex]
	state.streamed = true
	t[event.OutputIndex] = state
	return []models.ModelEvent{{Kind: models.ModelEventKindTextDelta, Text: event.Delta, Phase: state.phase}}
}

// finish is what a finished message item adds to what streamed of it: its text
// when none streamed, or its phase when the item named none as it began.
func (t responsesTexts) finish(index int, item responsesOutputItem) []models.ModelEvent {
	phase := responsesPhase(item.Phase)
	if t[index].streamed {
		if phase == "" || t[index].phase != "" {
			return nil
		}
		return []models.ModelEvent{{Kind: models.ModelEventKindTextDelta, Phase: phase}}
	}
	var out []models.ModelEvent
	for _, content := range item.Content {
		if content.Type == "output_text" && content.Text != "" {
			out = append(out, models.ModelEvent{Kind: models.ModelEventKindTextDelta, Text: content.Text, Phase: phase})
		}
	}
	return out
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

func (s *responsesDecoder) ensureResponsesCall(index int, item *responsesOutputItem) {
	if item.Type != "function_call" && item.Type != "tool_search_call" {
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
	if item.Type == "tool_search_call" {
		// The Model's search is a call to our search tool.
		call.name = s.searchToolName()
	}
	if item.Arguments != "" {
		call.arguments = string(item.Arguments)
	}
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
	if item.Type != "function_call" && item.Type != "tool_search_call" {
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

// searchToolName is the provider name the search tool was sent under.
func (s *responsesDecoder) searchToolName() string {
	for name, id := range s.nameMap {
		if isSearchToolID(id) {
			return name
		}
	}
	return models.SearchToolName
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

func (s *responsesDecoder) finishResponsesResponse(response *responsesResponse) {
	if response == nil {
		s.finishWithError(fmt.Errorf("model: Responses completion has no response"))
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
