package core

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/models"
)

// strictTool declares only path and refuses any other member, and keeps the
// arguments it ran with.
type strictTool struct{ got *[]byte }

func (strictTool) Spec() models.ToolSpec {
	return models.ToolSpec{ID: "strict", Effect: models.ToolEffectRead, InputSchema: json.RawMessage(
		`{"type":"object","properties":{"path":{"type":"string"}},"required":["path"],"additionalProperties":false}`)}
}

func (s strictTool) Execute(_ context.Context, use models.ToolUse, _ models.ToolProgressFunc) (models.ToolResult, error) {
	*s.got = use.Arguments
	return models.ToolResult{Content: []models.ContentPart{{Kind: models.ContentKindText, Text: "ok"}}}, nil
}

// A Tool that does not declare a tool call recap still runs a call that carries
// one, without it, and the call in the history keeps it.
func TestEveryToolTakesAToolCallRecap(t *testing.T) {
	t.Parallel()
	args := `{"path":"a.txt","tool_call_recap":"read the notes"}`
	model := &recordingModel{scripts: [][]models.ModelEvent{
		{
			{Kind: models.ModelEventKindToolCall, ToolCall: &models.ToolCall{ID: "c1", ToolID: "strict", Arguments: []byte(args)}},
			{Kind: models.ModelEventKindDone, StopReason: models.StopReasonToolCalls},
		},
		finalScript("done"),
	}}
	var got []byte
	agent := newSearchSession(t, model, WithTools(strictTool{got: &got}))
	if _, err := agent.Prompt(context.Background(), models.UserMessage("go")); err != nil {
		t.Fatal(err)
	}
	if result := onlyCommittedResult(t, agent); result.Code != "" || !result.Executed {
		t.Fatalf("result = %+v, want it executed with no code", result)
	}
	if string(got) != `{"path":"a.txt"}` {
		t.Fatalf("the Tool got %s, want the arguments without the tool call recap", got)
	}
	var kept string
	for _, message := range agent.history.transcript.Messages() {
		for _, call := range message.ToolCalls {
			kept = string(call.Arguments)
		}
	}
	if !strings.Contains(kept, `"tool_call_recap":"read the notes"`) {
		t.Fatalf("the call in the history = %s, want its tool call recap", kept)
	}
}
