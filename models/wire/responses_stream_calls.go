package wire

import (
	"cmp"
	"maps"
	"slices"

	"github.com/jinhuang712/gotato/models"
)

// responsesCall is a function call of one reply, as far as it streamed.
type responsesCall struct {
	id, callID, name, arguments string
	// whole records that the arguments arrived to their end, through
	// response.function_call_arguments.done or response.output_item.done.
	whole bool
	// delivered records that the call was added to the reply.
	delivered bool
}

// named reports whether the call can be told: it has a name and a call_id.
func (c *responsesCall) named() bool { return c.name != "" && c.callID != "" }

// callAt returns the call at an output index, starting one if there is none.
func (d *responsesDecoder) callAt(index int) *responsesCall {
	call := d.calls[index]
	if call == nil {
		call = &responsesCall{}
		d.calls[index] = call
	}
	return call
}

// learn takes what an item says of its call over what was known.
func (c *responsesCall) learn(item responsesOutputItem) {
	c.id = cmp.Or(item.ID, c.id)
	c.callID = cmp.Or(item.CallID, c.callID)
	c.name = cmp.Or(item.Name, c.name)
	c.arguments = cmp.Or(item.Arguments, c.arguments)
}

// callDone takes a finished call. One with no name or call_id waits for the end
// of the reply, which fails.
func (d *responsesDecoder) callDone(index int, item responsesOutputItem) {
	call := d.callAt(index)
	call.learn(item)
	call.whole = true
	if call.named() {
		d.deliver(call)
	}
}

// deliver adds a call, once. The call ID is the one the Session and its Tool
// Result use; the provider's item ID is the wire's own, so it travels as the
// Signature.
func (d *responsesDecoder) deliver(call *responsesCall) {
	if call.delivered {
		return
	}
	call.delivered = true
	var signature []byte
	if call.id != "" {
		signature = []byte(call.id)
	}
	d.call(call.callID, call.name, call.arguments, signature)
}

// deliverCalls adds the calls not yet delivered, in output order. A call that
// the output limit cut off has incomplete arguments, so it is left out.
func (d *responsesDecoder) deliverCalls(stop models.StopReason) error {
	for _, index := range slices.Sorted(maps.Keys(d.calls)) {
		call := d.calls[index]
		if stop == models.StopReasonMaxTokens && !call.whole {
			continue
		}
		if !call.named() {
			// The model asked for a tool the stream cannot name. Ending the
			// Turn as a final answer would hide that.
			return protocolFailure("Responses function call at output index %d has no name or call_id", index)
		}
		d.deliver(call)
	}
	return nil
}
