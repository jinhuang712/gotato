package core

import (
	"slices"
	"testing"

	"github.com/jinhuang712/gotato/models"
)

// callingModel calls the Tool demo.echo in each of its first turns replies, by
// the same ID, as some providers do, and then answers.
func callingModel(turns int, id models.ToolCallID) *testModel {
	call := models.ToolCall{ID: id, ToolID: "demo.echo", Arguments: []byte(`{"value":"x"}`)}
	asks := []models.ModelEvent{
		{Kind: models.ModelEventKindToolCallOpened, ToolCall: &models.ToolCall{ID: id, ToolID: call.ToolID}},
		{Kind: models.ModelEventKindToolCall, ToolCall: &call},
		{Kind: models.ModelEventKindDone, StopReason: models.StopReasonToolCalls},
	}
	answers := []models.ModelEvent{
		{Kind: models.ModelEventKindTextDelta, Text: "Done."},
		{Kind: models.ModelEventKindDone, StopReason: models.StopReasonEndTurn},
	}
	return &testModel{scripts: append(slices.Repeat([][]models.ModelEvent{asks}, turns), answers)}
}

// An ID that a provider uses in several replies names one call of the Session
// each time: in the Events, in the calls and in their results, also when the
// Session that made the first call was another one over the same Transcript.
func TestEachCallOfASessionHasAnIDOfItsOwn(t *testing.T) {
	t.Parallel()
	transcript := &memoryTranscript{}
	var opened, started []models.ToolCallID
	for _, turns := range []int{1, 2} {
		s, err := NewSession(t.Context(), WithTranscript(transcript), WithModel(callingModel(turns, "call_0")), WithTools(&scriptedTool{}))
		if err != nil {
			t.Fatal(err)
		}
		events := recordAll(t, s)
		if _, err := s.Prompt(t.Context(), models.UserMessage("go")); err != nil {
			t.Fatal(err)
		}
		if err := s.Close(t.Context()); err != nil {
			t.Fatal(err)
		}
		for _, event := range events.events() {
			switch e := event.(type) {
			case ToolCallOpened:
				opened = append(opened, e.CallID)
			case ToolStarted:
				started = append(started, e.CallID)
			}
		}
	}
	var called, answered []models.ToolCallID
	for _, message := range transcript.Messages() {
		for _, call := range message.ToolCalls {
			called = append(called, call.ID)
		}
		if message.ToolResult != nil {
			answered = append(answered, message.ToolResult.CallID)
		}
	}
	want := []models.ToolCallID{"call_0", "call_0-2", "call_0-3"}
	for name, got := range map[string][]models.ToolCallID{"opened": opened, "started": started, "called": called, "answered": answered} {
		if !slices.Equal(got, want) {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
}
