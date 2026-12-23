package core

import (
	"strconv"

	"github.com/jinhuang712/gotato/models"
)

// callIDs are the IDs of a Session's Tool calls, each of one call. A provider
// promises an ID to be of one call within one reply, and some begin anew with
// each reply, while whoever reads a Session finds the result of a call by its
// ID. So a call whose ID the Session holds already gets another, before anybody
// hears of the call.
type callIDs map[models.ToolCallID]bool

// add notes the calls of message.
func (ids callIDs) add(message models.Message) {
	for _, call := range message.ToolCalls {
		ids[call.ID] = true
	}
}

// own is event with an ID of the Session's own for the call it carries. The
// events of one call get the same ID, since the calls of a reply are added when
// it is committed.
// [LIMITATION] a call from before the last Checkpoint is unknown once the Session is loaded again, so its ID can return.
func (ids callIDs) own(event models.ModelEvent) models.ModelEvent {
	if event.ToolCall == nil || !ids[event.ToolCall.ID] {
		return event
	}
	call := *event.ToolCall
	for n := 2; ids[call.ID]; n++ {
		call.ID = event.ToolCall.ID + models.ToolCallID("-"+strconv.Itoa(n))
	}
	event.ToolCall = &call
	return event
}
