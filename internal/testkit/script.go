package testkit

import (
	"context"
	"encoding/json"
	"io"
	"strconv"
	"time"

	"github.com/jinhuang712/gotato/models"
)

// Script is the ModelEvent sequence one Model call streams.
type Script []models.ModelEvent

// Text builds a Script that streams text and ends the Turn.
func Text(text string) Script {
	return Script{
		{Kind: models.ModelEventKindTextDelta, Text: text},
		{Kind: models.ModelEventKindDone, StopReason: models.StopReasonEndTurn},
	}
}

// ToolCalls builds a Script that requests the given Tool calls.
func ToolCalls(calls ...models.ToolCall) Script {
	out := make(Script, 0, len(calls)+1)
	for i := range calls {
		call := calls[i]
		out = append(out, models.ModelEvent{Kind: models.ModelEventKindToolCall, ToolCall: &call})
	}
	return append(out, models.ModelEvent{Kind: models.ModelEventKindDone, StopReason: models.StopReasonToolCalls})
}

// Call builds a Script that calls one Tool with arguments as JSON. Its ID is
// "call-" and n, which the caller keeps unique in the Session: the number of
// Messages in the request serves well.
func Call(n int, toolID string, arguments any) Script {
	return ToolCalls(toolCall(models.ToolCallID("call-"+strconv.Itoa(n)), toolID, arguments))
}

// toolCall is a Tool call with arguments as JSON.
func toolCall(id models.ToolCallID, toolID string, arguments any) models.ToolCall {
	encoded, err := json.Marshal(arguments)
	if err != nil {
		panic("testkit: the arguments of " + toolID + ": " + err.Error())
	}
	return models.ToolCall{ID: id, ToolID: toolID, Arguments: encoded}
}

// stream plays a Script as the reply of a Model.
type stream struct {
	events []models.ModelEvent
	index  int
	block  <-chan struct{}
	delay  time.Duration
}

func (s *stream) Recv(ctx context.Context) (models.ModelEvent, error) {
	if s.block != nil {
		select {
		case <-s.block:
			s.block = nil
		case <-ctx.Done():
			return models.ModelEvent{}, ctx.Err()
		}
	}
	if s.delay > 0 && s.index < len(s.events) {
		timer := time.NewTimer(s.delay)
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-ctx.Done():
			return models.ModelEvent{}, ctx.Err()
		}
	}
	if err := ctx.Err(); err != nil {
		return models.ModelEvent{}, err
	}
	if s.index >= len(s.events) {
		return models.ModelEvent{}, io.EOF
	}
	event := s.events[s.index]
	s.index++
	return event, nil
}

func (*stream) Close() error { return nil }
