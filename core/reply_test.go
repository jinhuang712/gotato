package core_test

import (
	"testing"

	"github.com/jinhuang712/gotato/core"
)

// A reply that would pass its bound is refused at the event that passes it,
// and what CutOff keeps is the text received before it.
func TestReplyBuilderRefusesTheEventPastItsBound(t *testing.T) {
	reply := core.NewReplyBuilder(core.Message{ID: "m1"}, 8)
	if err := reply.Add(core.ModelEvent{Kind: core.ModelEventKindTextDelta, Text: "12345"}); err != nil {
		t.Fatal(err)
	}
	err := reply.Add(core.ModelEvent{Kind: core.ModelEventKindTextDelta, Text: "6789"})
	if err == nil || err.Code != core.CodeLimitExceeded || err.Details["limit"] != "MaxMessageBytes" {
		t.Fatalf("Add past the bound = %v, want limit_exceeded naming MaxMessageBytes", err)
	}
	cut := reply.CutOff()
	if cut.ID != "m1" || core.TextOf(cut) != "12345" || cut.StopReason != core.StopReasonCutOff {
		t.Fatalf("CutOff = %+v, want the first delta, cut off", cut)
	}
}

// A Tool Call without an ID, or with an ID already used, breaks the protocol.
func TestReplyBuilderRefusesABadToolCall(t *testing.T) {
	reply := core.NewReplyBuilder(core.Message{}, 0)
	call := core.ToolCall{ID: "c1", ToolID: "echo", Arguments: []byte(`{}`)}
	if err := reply.Add(core.ModelEvent{Kind: core.ModelEventKindToolCall, ToolCall: &call}); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []*core.ToolCall{nil, {ToolID: "echo"}, &call} {
		if err := reply.Add(core.ModelEvent{Kind: core.ModelEventKindToolCall, ToolCall: bad}); err == nil || err.Code != core.CodeModelProtocolFailure {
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
