package core

import (
	"context"
	"reflect"
	"testing"

	"github.com/jinhuang712/gotato/models"
)

// Observed: an assistant reply was stored as one Part per streamed delta
// ("I", "'ll", " start", ...), so a Mow Worker transcript of 113 messages
// took 827 KB, and the Responses wire replayed every fragment as its own
// output message. The Message holds one Part per contiguous block of one
// kind, and a Reasoning block closes when its signature arrives.
func TestStreamedDeltasCoalesceIntoBlocks(t *testing.T) {
	t.Parallel()
	sig := []byte(`{"id":"rs_1"}`)
	model := &testModel{scripts: [][]models.ModelEvent{{
		{Kind: models.ModelEventKindReasoningDelta, Text: "think"},
		{Kind: models.ModelEventKindReasoningDelta, Text: " hard"},
		{Kind: models.ModelEventKindReasoningDone, ReasoningArtifact: sig},
		{Kind: models.ModelEventKindReasoningDelta, Text: "second"},
		{Kind: models.ModelEventKindReasoningDelta, Text: " thought"},
		{Kind: models.ModelEventKindTextDelta, Text: "hel"},
		{Kind: models.ModelEventKindTextDelta, Text: "lo"},
		{Kind: models.ModelEventKindTextDelta, Text: " world"},
		{Kind: models.ModelEventKindReasoningDelta, Text: "again"},
		{Kind: models.ModelEventKindTextDelta, Text: "!"},
		{Kind: models.ModelEventKindDone, StopReason: models.StopReasonEndTurn},
	}}}
	agent, err := NewSession(context.Background(), WithModel(model))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = agent.Close(context.Background()) }()
	result, err := agent.Prompt(context.Background(), models.UserMessage("go"))
	if err != nil {
		t.Fatal(err)
	}
	want := []models.ContentPart{
		{Kind: models.ContentKindReasoning, Text: "think hard", Signature: sig},
		{Kind: models.ContentKindReasoning, Text: "second thought"},
		{Kind: models.ContentKindText, Text: "hello world"},
		{Kind: models.ContentKindReasoning, Text: "again"},
		{Kind: models.ContentKindText, Text: "!"},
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
	t.Parallel()
	first := []byte(`{"type":"thinking","thinking":"think","signature":"s1"}`)
	second := []byte(`{"type":"redacted_thinking","data":"d2"}`)
	for _, tc := range []struct {
		name   string
		events []models.ModelEvent
		want   []models.ContentPart
	}{
		{
			name: "thinking then redacted",
			events: []models.ModelEvent{
				{Kind: models.ModelEventKindReasoningDelta, Text: "thi"},
				{Kind: models.ModelEventKindReasoningDelta, Text: "nk"},
				{Kind: models.ModelEventKindReasoningDone, ReasoningArtifact: first},
				{Kind: models.ModelEventKindReasoningDone, ReasoningArtifact: second},
				{Kind: models.ModelEventKindTextDelta, Text: "answer"},
				{Kind: models.ModelEventKindDone, StopReason: models.StopReasonEndTurn},
			},
			want: []models.ContentPart{
				{Kind: models.ContentKindReasoning, Text: "think", Signature: first},
				{Kind: models.ContentKindReasoning, Signature: second},
				{Kind: models.ContentKindText, Text: "answer"},
			},
		},
		{
			name: "two blocks without deltas",
			events: []models.ModelEvent{
				{Kind: models.ModelEventKindReasoningDone, ReasoningArtifact: first},
				{Kind: models.ModelEventKindReasoningDone, ReasoningArtifact: second},
				{Kind: models.ModelEventKindTextDelta, Text: "answer"},
				{Kind: models.ModelEventKindDone, StopReason: models.StopReasonEndTurn},
			},
			want: []models.ContentPart{
				{Kind: models.ContentKindReasoning, Signature: first},
				{Kind: models.ContentKindReasoning, Signature: second},
				{Kind: models.ContentKindText, Text: "answer"},
			},
		},
		{
			name: "signed block after text",
			events: []models.ModelEvent{
				{Kind: models.ModelEventKindReasoningDelta, Text: "think"},
				{Kind: models.ModelEventKindReasoningDone, ReasoningArtifact: first},
				{Kind: models.ModelEventKindTextDelta, Text: "answer"},
				{Kind: models.ModelEventKindReasoningDone, ReasoningArtifact: second},
				{Kind: models.ModelEventKindDone, StopReason: models.StopReasonEndTurn},
			},
			want: []models.ContentPart{
				{Kind: models.ContentKindReasoning, Text: "think", Signature: first},
				{Kind: models.ContentKindText, Text: "answer"},
				{Kind: models.ContentKindReasoning, Signature: second},
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			model := &testModel{scripts: [][]models.ModelEvent{tc.events}}
			agent, err := NewSession(context.Background(), WithModel(model))
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = agent.Close(context.Background()) }()
			result, err := agent.Prompt(context.Background(), models.UserMessage("go"))
			if err != nil {
				t.Fatal(err)
			}
			if got := result.FinalMessage.Parts; !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("parts = %#v\nwant %#v", got, tc.want)
			}
		})
	}
}
