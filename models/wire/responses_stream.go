package wire

import (
	"cmp"

	"github.com/jinhuang712/gotato/models"
)

// responsesDecoder reads the reply of one Responses attempt.
type responsesDecoder struct {
	replyEvents

	// calls and messages are the items of the reply by output index, as far
	// as they streamed.
	calls    map[int]*responsesCall
	messages map[int]*responsesMessageState
}

func newResponsesDecoder(names wireNames) *responsesDecoder {
	return &responsesDecoder{names: names, calls: make(map[int]*responsesCall), messages: make(map[int]*responsesMessageState)}
}

// Decode reads one event. A body that ends before a response.completed,
// response.incomplete or response.failed is handed back to the stream loop as
// an interruption.
func (d *responsesDecoder) Decode(event SSEEvent) ([]models.ModelEvent, bool, error) {
	if event.End || event.Data == "" || event.Data == "[DONE]" {
		return d.take(nil)
	}
	var parsed responsesEvent
	if err := readEvent(event.Data, &parsed); err != nil {
		return d.take(err)
	}
	return d.take(d.process(parsed))
}

func (d *responsesDecoder) process(event responsesEvent) error {
	if event.Response != nil {
		d.learn(*event.Response)
	}
	switch event.Type {
	case "response.completed", "response.incomplete":
		return d.complete(event.Response)
	case "response.failed":
		reason := providerError{Message: event.Message}
		if event.Response != nil && event.Response.Error != nil {
			reason = *event.Response.Error
		}
		return reason.during("Responses response failed")
	case "error":
		return providerError{Message: event.Message, Code: event.Code}.during("Responses stream error")
	case "response.output_item.added", "response.output_item.done":
		return d.item(event)
	default:
		d.delta(event)
	}
	return nil
}

// learn takes what an event says of the whole reply so far: its model, and what
// it used.
func (d *responsesDecoder) learn(response responsesResponse) {
	d.model = cmp.Or(response.Model, d.model)
	if response.Usage != nil {
		d.used(response.Usage.usage())
	}
}

// item takes an event about a whole output item: that it began, with what is
// known of it, or that it is finished.
func (d *responsesDecoder) item(event responsesEvent) error {
	if len(event.Item) == 0 {
		return nil
	}
	var item responsesOutputItem
	if err := readEvent(string(event.Item), &item); err != nil {
		return err
	}
	if event.Type == "response.output_item.added" {
		d.itemAdded(event.OutputIndex, item)
		return nil
	}
	switch item.Type {
	case "function_call":
		d.callDone(event.OutputIndex, item)
	case "message":
		d.messageDone(event.OutputIndex, item)
	case "reasoning":
		// A later request sends the item back as it came, with the fields
		// this wire does not read.
		d.signed(event.Item)
	}
	return nil
}

// itemAdded takes what an item says of itself as it begins.
func (d *responsesDecoder) itemAdded(index int, item responsesOutputItem) {
	switch item.Type {
	case "function_call":
		call := d.callAt(index)
		call.learn(item)
		if call.named() {
			d.opened(call.callID, call.name)
		}
	case "message":
		d.messageAt(index).phase = responsesPhase(item.Phase)
	}
}

// delta takes an event about a piece of an output item.
func (d *responsesDecoder) delta(event responsesEvent) {
	switch event.Type {
	case "response.output_text.delta", "response.refusal.delta":
		message := d.messageAt(event.OutputIndex)
		message.streamed = message.streamed || event.Delta != ""
		d.text(event.Delta, message.phase)
	case "response.reasoning_summary_text.delta", "response.reasoning_text.delta":
		d.reasoning(event.Delta, "")
	case "response.function_call_arguments.delta":
		d.callAt(event.OutputIndex).arguments += event.Delta
	case "response.function_call_arguments.done":
		d.callAt(event.OutputIndex).arguments = event.Arguments
	}
}

// complete ends the reply: the calls not yet delivered, and its stop.
func (d *responsesDecoder) complete(response *responsesResponse) error {
	if response == nil {
		return protocolFailure("Responses completion has no response")
	}
	stop, err := responsesStops.read(response.stop())
	if err != nil && response.Error != nil {
		return response.Error.during("Responses response failed")
	}
	if err != nil {
		return err
	}
	if err := d.deliverCalls(stop); err != nil {
		return err
	}
	d.done(stop)
	return nil
}

func (u responsesUsage) usage() models.Usage {
	return models.Usage{
		InputTokens:      u.InputTokens,
		OutputTokens:     u.OutputTokens,
		TotalTokens:      u.TotalTokens,
		CacheReadTokens:  u.InputTokensDetails.CachedTokens,
		CacheWriteTokens: u.InputTokensDetails.CacheWriteTokens,
	}
}

// stop is the provider's word for how the response ended: its status, or why it
// is incomplete.
func (r responsesResponse) stop() string {
	if r.Status == "incomplete" {
		return cmp.Or(r.IncompleteDetails.Reason, r.Status)
	}
	return r.Status
}

// responsesStops are the words of a whole response.
var responsesStops = stopWords{api: "Responses", whole: map[string]models.StopReason{
	"completed":         models.StopReasonEndTurn,
	"max_output_tokens": models.StopReasonMaxTokens,
}}
