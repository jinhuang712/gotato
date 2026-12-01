package gotato

import (
	"context"
	"reflect"
	"testing"

	"github.com/jinhuang712/gotato/core"
)

// Observed: an assistant reply was stored as one Part per streamed delta
// ("I", "'ll", " start", ...), so a Mow Worker transcript of 113 messages
// took 827 KB, and the Responses wire replayed every fragment as its own
// output message. The Message holds one Part per contiguous block of one
// kind, and a Reasoning block closes when its signature arrives.
func TestStreamedDeltasCoalesceIntoBlocks(t *testing.T) {
	sig := []byte(`{"id":"rs_1"}`)
	model := &testModel{scripts: [][]core.ModelEvent{{
		{Kind: core.ModelEventKindReasoningDelta, Text: "think"},
		{Kind: core.ModelEventKindReasoningDelta, Text: " hard"},
		{Kind: core.ModelEventKindReasoningDone, ReasoningArtifact: sig},
		{Kind: core.ModelEventKindReasoningDelta, Text: "second"},
		{Kind: core.ModelEventKindReasoningDelta, Text: " thought"},
		{Kind: core.ModelEventKindTextDelta, Text: "hel"},
		{Kind: core.ModelEventKindTextDelta, Text: "lo"},
		{Kind: core.ModelEventKindTextDelta, Text: " world"},
		{Kind: core.ModelEventKindReasoningDelta, Text: "again"},
		{Kind: core.ModelEventKindTextDelta, Text: "!"},
		{Kind: core.ModelEventKindDone, StopReason: core.StopReasonEndTurn},
	}}}
	agent, err := NewSession(context.Background(), WithModel(model))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = agent.Close(context.Background()) }()
	result, err := agent.Prompt(context.Background(), core.UserMessage("go"))
	if err != nil {
		t.Fatal(err)
	}
	want := []core.ContentPart{
		{Kind: core.ContentKindReasoning, Text: "think hard", Signature: sig},
		{Kind: core.ContentKindReasoning, Text: "second thought"},
		{Kind: core.ContentKindText, Text: "hello world"},
		{Kind: core.ContentKindReasoning, Text: "again"},
		{Kind: core.ContentKindText, Text: "!"},
	}
	if got := result.FinalMessage.Parts; !reflect.DeepEqual(got, want) {
		t.Fatalf("parts = %#v\nwant %#v", got, want)
	}
	if result.Metrics.TextBytes != uint64(len("hello world!")) {
		t.Fatalf("text bytes = %d", result.Metrics.TextBytes)
	}
}

// A reasoning block that streams no deltas still ends with its own
// ModelEventKindReasoningDone: an Anthropic redacted_thinking block, a thinking block
// with its display omitted, a Responses reasoning item without a summary. The
// Session signed the last reasoning Part on every Done, so the second block's
// signature overwrote the first block's, and the first block was lost on
// replay. Each Done that finds no unsigned reasoning Part starts a new one.
func TestReasoningDoneWithoutDeltasKeepsEachBlock(t *testing.T) {
	first := []byte(`{"type":"thinking","thinking":"think","signature":"s1"}`)
	second := []byte(`{"type":"redacted_thinking","data":"d2"}`)
	for _, tc := range []struct {
		name   string
		events []core.ModelEvent
		want   []core.ContentPart
	}{
		{
			name: "thinking then redacted",
			events: []core.ModelEvent{
				{Kind: core.ModelEventKindReasoningDelta, Text: "thi"},
				{Kind: core.ModelEventKindReasoningDelta, Text: "nk"},
				{Kind: core.ModelEventKindReasoningDone, ReasoningArtifact: first},
				{Kind: core.ModelEventKindReasoningDone, ReasoningArtifact: second},
				{Kind: core.ModelEventKindTextDelta, Text: "answer"},
				{Kind: core.ModelEventKindDone, StopReason: core.StopReasonEndTurn},
			},
			want: []core.ContentPart{
				{Kind: core.ContentKindReasoning, Text: "think", Signature: first},
				{Kind: core.ContentKindReasoning, Signature: second},
				{Kind: core.ContentKindText, Text: "answer"},
			},
		},
		{
			name: "two blocks without deltas",
			events: []core.ModelEvent{
				{Kind: core.ModelEventKindReasoningDone, ReasoningArtifact: first},
				{Kind: core.ModelEventKindReasoningDone, ReasoningArtifact: second},
				{Kind: core.ModelEventKindTextDelta, Text: "answer"},
				{Kind: core.ModelEventKindDone, StopReason: core.StopReasonEndTurn},
			},
			want: []core.ContentPart{
				{Kind: core.ContentKindReasoning, Signature: first},
				{Kind: core.ContentKindReasoning, Signature: second},
				{Kind: core.ContentKindText, Text: "answer"},
			},
		},
		{
			name: "signed block after text",
			events: []core.ModelEvent{
				{Kind: core.ModelEventKindReasoningDelta, Text: "think"},
				{Kind: core.ModelEventKindReasoningDone, ReasoningArtifact: first},
				{Kind: core.ModelEventKindTextDelta, Text: "answer"},
				{Kind: core.ModelEventKindReasoningDone, ReasoningArtifact: second},
				{Kind: core.ModelEventKindDone, StopReason: core.StopReasonEndTurn},
			},
			want: []core.ContentPart{
				{Kind: core.ContentKindReasoning, Text: "think", Signature: first},
				{Kind: core.ContentKindText, Text: "answer"},
				{Kind: core.ContentKindReasoning, Signature: second},
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			model := &testModel{scripts: [][]core.ModelEvent{tc.events}}
			agent, err := NewSession(context.Background(), WithModel(model))
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = agent.Close(context.Background()) }()
			result, err := agent.Prompt(context.Background(), core.UserMessage("go"))
			if err != nil {
				t.Fatal(err)
			}
			if got := result.FinalMessage.Parts; !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("parts = %#v\nwant %#v", got, tc.want)
			}
		})
	}
}
