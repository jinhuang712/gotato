package core

import (
	"slices"
	"testing"

	"github.com/jinhuang712/gotato/models"
)

func TestAssembleRequestLayout(t *testing.T) {
	t.Parallel()
	built := ModelContext{
		SystemInstructions: "be helpful",
		System:             []ContextBlock{{Tag: "rules", Text: "- one\n- two"}},
		Messages: []models.Message{
			{ID: "m1", Role: models.RoleUser, Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: "hi", Metadata: map[string]string{"x": "y"}}}, Usage: models.Usage{TotalTokens: 3}},
			{ID: "m2", Role: models.RoleAssistant, Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: "hello"}}, StopReason: models.StopReasonEndTurn},
			{ID: "m3", Role: models.RoleUser, Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: "now"}}},
		},
	}
	tools := []models.ToolSpec{{ID: "b", InputSchema: []byte(`{"type":"object"}`)}, {ID: "a", InputSchema: []byte(`{"type":"object"}`)}}
	request, hash := assembleRequest(built, tools)

	if request.SystemInstructions != "be helpful\n\n<rules>\n- one\n- two\n</rules>\n\n"+TagsSentence {
		t.Fatalf("system = %q", request.SystemInstructions)
	}
	if request.Tools[0].ID != "a" || request.Tools[1].ID != "b" {
		t.Fatalf("tools not sorted: %+v", request.Tools)
	}
	if request.Messages[0].ID != "" || request.Messages[0].Usage.TotalTokens != 0 || request.Messages[0].Parts[0].Metadata != nil || request.Messages[1].StopReason != "" {
		t.Fatalf("runtime fields leaked: %+v", request.Messages[:2])
	}
	// The last Message goes as committed: nothing is appended to it.
	if tail := request.Messages[2]; models.TextOf(tail) != "now" || len(tail.Parts) != 1 {
		t.Fatalf("tail = %+v", tail)
	}
	if len(hash) != 16 {
		t.Fatalf("hash = %q", hash)
	}
	// The message breakpoint is on the last Message, so the whole request is
	// cached for the next Turn.
	want := []models.CacheBreakpoint{{After: models.CacheAnchorAfterSystem}, {After: models.CacheAnchorAfterTools}, {After: models.CacheAnchorAfterMessage, Index: 2}}
	if len(request.CacheBreakpoints) != len(want) {
		t.Fatalf("breakpoints = %+v", request.CacheBreakpoints)
	}
	for i := range want {
		if request.CacheBreakpoints[i] != want[i] {
			t.Fatalf("breakpoint %d = %+v", i, request.CacheBreakpoints[i])
		}
	}
	// The original Context is untouched.
	if len(built.Messages[2].Parts) != 1 {
		t.Fatal("assembleRequest mutated the built Context")
	}
}

func TestAssembleRequestCachesEvenTheFirstPrompt(t *testing.T) {
	t.Parallel()
	built := ModelContext{Messages: []models.Message{models.UserMessage("first")}}
	request, _ := assembleRequest(built, nil)
	// With no instruction the system part is TagsSentence alone, so it has
	// its breakpoint like any other.
	want := []models.CacheBreakpoint{{After: models.CacheAnchorAfterSystem}, {After: models.CacheAnchorAfterMessage, Index: 0}}
	if !slices.Equal(request.CacheBreakpoints, want) {
		t.Fatalf("breakpoints for a one-message request = %+v, want %+v", request.CacheBreakpoints, want)
	}
	if empty, _ := assembleRequest(ModelContext{}, nil); !slices.Equal(empty.CacheBreakpoints, want[:1]) {
		t.Fatalf("breakpoints for an empty request = %+v", empty.CacheBreakpoints)
	}
}

func TestAssembleRequestLeavesAToolResultAsTheToolReturnedIt(t *testing.T) {
	t.Parallel()
	built := ModelContext{
		Messages: []models.Message{
			models.UserMessage("u"),
			{Role: models.RoleToolResult, ToolResult: &models.ToolResult{CallID: "c", Status: models.ToolResultStatusOK}, Parts: []models.ContentPart{{Kind: models.ContentKindJSON, Text: `{"r":1}`}}},
		},
	}
	request, _ := assembleRequest(built, nil)
	if parts := request.Messages[1].Parts; len(parts) != 1 || parts[0].Text != `{"r":1}` {
		t.Fatalf("tool result parts = %+v", parts)
	}
}

func TestForModelKeepsSignatureAndToolResults(t *testing.T) {
	t.Parallel()
	messages := []models.Message{
		{
			Role:      models.RoleAssistant,
			Parts:     []models.ContentPart{{Kind: models.ContentKindReasoning, Text: "r", Signature: []byte{1}}},
			ToolCalls: []models.ToolCall{{ID: "c", ToolID: "t", Arguments: []byte(`{}`)}},
		},
		{Role: models.RoleToolResult, ToolResult: &models.ToolResult{
			CallID: "c", Status: models.ToolResultStatusOK, Executed: true, Metadata: map[string]string{"k": "v"},
			Content: []models.ContentPart{{Kind: models.ContentKindText, Text: "ok", Metadata: map[string]string{"z": "1"}}},
		}},
	}
	out := ForModel(messages)
	if len(out[0].Parts[0].Signature) != 1 || len(out[0].ToolCalls) != 1 {
		t.Fatalf("provider artifacts dropped: %+v", out[0])
	}
	if r := out[1].ToolResult; r == nil || r.CallID != "c" || r.Metadata != nil || r.Content != nil {
		t.Fatalf("tool result metadata = %+v", r)
	}
	if parts := out[1].Parts; len(parts) != 1 || parts[0].Text != "ok" || parts[0].Metadata != nil {
		t.Fatalf("tool result parts = %+v", parts)
	}
	// Mutating the output never touches the input.
	out[0].ToolCalls[0].Arguments[0] = 'x'
	if string(messages[0].ToolCalls[0].Arguments) != "{}" {
		t.Fatal("ForModel aliased the input")
	}
}

func TestForModelDeepCopiesToolResultSignature(t *testing.T) {
	t.Parallel()
	signature := []byte("sig")
	data := []byte("png")
	message := models.Message{
		Role: models.RoleToolResult,
		ToolResult: &models.ToolResult{
			CallID:  "c1",
			Status:  models.ToolResultStatusOK,
			Content: []models.ContentPart{{Kind: models.ContentKindImage, Data: data, Signature: signature}},
		},
	}
	out := ForModel([]models.Message{message})
	if len(out[0].Parts) != 1 || out[0].ToolResult.Content != nil {
		t.Fatalf("ForModel did not put legacy content in Parts alone: %+v", out[0])
	}
	out[0].Parts[0].Signature[0] = 'X'
	out[0].Parts[0].Data[0] = 'X'
	if signature[0] != 's' || data[0] != 'p' {
		t.Fatal("ForModel shares legacy Tool Result part bytes with the input")
	}
}

func TestForModelIsolatesPartBytes(t *testing.T) {
	t.Parallel()
	data := []byte("png")
	signature := []byte("sig")
	message := models.Message{Role: models.RoleUser, Parts: []models.ContentPart{{Kind: models.ContentKindImage, Data: data, Signature: signature}}}
	out := ForModel([]models.Message{message})
	out[0].Parts[0].Data[0] = 'X'
	out[0].Parts[0].Signature[0] = 'X'
	if message.Parts[0].Data[0] != 'p' || message.Parts[0].Signature[0] != 's' {
		t.Fatal("ForModel shares Part bytes with the input")
	}
}
