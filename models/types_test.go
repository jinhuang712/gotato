package models

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestMessageCloneIsolatesToolCallArguments(t *testing.T) {
	arguments := []byte(`{"a":1}`)
	message := Message{Role: RoleAssistant, ToolCalls: []ToolCall{{ID: "c1", ToolID: "t", Arguments: arguments}}}
	clone := message.Clone()
	clone.ToolCalls[0].Arguments[0] = 'X'
	if message.ToolCalls[0].Arguments[0] != '{' {
		t.Fatal("Message.Clone shares ToolCall.Arguments with the original")
	}
}

func TestToolResultCloneIsolatesSignature(t *testing.T) {
	signature := []byte("sig")
	result := ToolResult{Status: ToolResultStatusOK, Content: []ContentPart{{Kind: ContentKindText, Text: "x", Signature: signature}}}
	clone := result.Clone()
	clone.Content[0].Signature[0] = 'X'
	if result.Content[0].Signature[0] != 's' {
		t.Fatal("ToolResult.Clone shares ContentPart.Signature")
	}
}

// TextOf is what a message says: its text and JSON Parts. Reasoning is the model's
// thinking and must not leak into a final answer, a summary, or a replayed
// content field; ReasoningOf returns it separately.
func TestTextOfIsTextAndJSONWithoutReasoning(t *testing.T) {
	m := Message{Role: RoleAssistant, Parts: []ContentPart{
		{Kind: ContentKindReasoning, Text: "let me think"},
		{Kind: ContentKindText, Text: "the answer"},
		{Kind: ContentKindReasoning, Text: " again"},
		{Kind: ContentKindJSON, Text: `: {"n":1}`},
	}}
	if got := TextOf(m); got != `the answer: {"n":1}` {
		t.Fatalf("TextOf = %q", got)
	}
	if got := ReasoningOf(m); got != "let me think again" {
		t.Fatalf("ReasoningOf = %q", got)
	}
}

// A ToolUse describes a call before it runs, so it carries no outcome. The
// outcome is the ToolResult that a PostToolUse extension receives.
func TestToolUseCarriesNoOutcome(t *testing.T) {
	encoded, err := json.Marshal(ToolUse{CallID: "call-1", ToolID: "demo.echo"})
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(encoded, &fields); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"executed", "result"} {
		if _, ok := fields[key]; ok {
			t.Errorf("ToolUse JSON has %q: %s", key, encoded)
		}
	}
}

// Two usages add up in every field, so one added later cannot be left out.
func TestUsageAddsEveryField(t *testing.T) {
	var one, two Usage
	for i := range reflect.TypeFor[Usage]().NumField() {
		reflect.ValueOf(&one).Elem().Field(i).SetUint(uint64(i + 1))
		reflect.ValueOf(&two).Elem().Field(i).SetUint(uint64(2 * (i + 1)))
	}
	if got := one.Add(one); got != two {
		t.Errorf("sum = %+v, want %+v", got, two)
	}
}

// A Sampling laid over another wins in every field it sets, and leaves the
// other's in each it does not.
func TestSamplingOverWinsWhereItIsSet(t *testing.T) {
	own := Sampling{Temperature: new(0.0), MaxTokens: 10, ReasoningEffort: "low", ReasoningSummary: "auto"}
	base := Sampling{Temperature: new(1.0), MaxTokens: 20, ReasoningEffort: "high", ReasoningSummary: "none"}
	if got := own.Over(base); got != own {
		t.Errorf("a full Sampling over another = %+v, want %+v", got, own)
	}
	if got := (Sampling{}).Over(base); got != base {
		t.Errorf("an empty Sampling over another = %+v, want %+v", got, base)
	}
}
