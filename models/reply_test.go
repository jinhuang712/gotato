package models_test

import (
	"testing"

	"github.com/jinhuang712/gotato/models"
)

// A reply that would pass its bound is refused at the event that passes it,
// and what CutOff keeps is the text received before it.
func TestReplyBuilderRefusesTheEventPastItsBound(t *testing.T) {
	reply := models.NewReplyBuilder(models.Message{ID: "m1"}, 8)
	if err := reply.Add(models.ModelEvent{Kind: models.ModelEventKindTextDelta, Text: "12345"}); err != nil {
		t.Fatal(err)
	}
	err := reply.Add(models.ModelEvent{Kind: models.ModelEventKindTextDelta, Text: "6789"})
	if err == nil || err.Code != models.CodeLimitExceeded || err.Details["limit"] != "MaxMessageBytes" {
		t.Fatalf("Add past the bound = %v, want limit_exceeded naming MaxMessageBytes", err)
	}
	cut := reply.CutOff()
	if cut.ID != "m1" || models.TextOf(cut) != "12345" || cut.StopReason != models.StopReasonCutOff {
		t.Fatalf("CutOff = %+v, want the first delta, cut off", cut)
	}
}

// A Tool Call without an ID, or with an ID already used, breaks the protocol.
func TestReplyBuilderRefusesABadToolCall(t *testing.T) {
	reply := models.NewReplyBuilder(models.Message{}, 0)
	call := models.ToolCall{ID: "c1", ToolID: "echo", Arguments: []byte(`{}`)}
	if err := reply.Add(models.ModelEvent{Kind: models.ModelEventKindToolCall, ToolCall: &call}); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []*models.ToolCall{nil, {ToolID: "echo"}, &call} {
		if err := reply.Add(models.ModelEvent{Kind: models.ModelEventKindToolCall, ToolCall: bad}); err == nil || err.Code != models.CodeModelProtocolFailure {
			t.Errorf("Add(%+v) = %v, want model_protocol_failure", bad, err)
		}
	}
	if got := reply.Message().ToolCalls; len(got) != 1 {
		t.Fatalf("ToolCalls = %+v, want the one good call", got)
	}
	if reply.CutOff().ID != "" {
		t.Fatal("CutOff of a reply with no text is a Message, want none")
	}
}
