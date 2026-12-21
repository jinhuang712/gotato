package record_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"

	"github.com/jinhuang712/gotato/core"
)

func snapshot(messages []models.Message) core.ContextSnapshot {
	return core.ContextSnapshot{SystemInstructions: "sys", Messages: messages}
}

func TestPrefixHashStableAcrossAppendOnlyTurns(t *testing.T) {
	t.Parallel()
	messages := toolConversation()
	builder := core.FullHistoryContext()
	tools := []models.ToolSpec{{ID: "t", InputSchema: []byte(`{"type":"object"}`)}}
	first, _ := record.Inspect(context.Background(), builder, snapshot(messages), tools)
	// Next Turn: the tail Message changed (a new assistant answer appended and
	// a new user prompt). Everything before the new tail is identical.
	next := append(append([]models.Message{}, messages...), models.UserMessage("u3"))
	second, _ := record.Inspect(context.Background(), builder, snapshot(next), tools)
	if first.PrefixHash == second.PrefixHash {
		t.Fatal("prefix must change when a message is appended before the tail")
	}
	// Runtime fields never reach the prompt: IDs and usage differ, hash equal.
	altered := make([]models.Message, len(next))
	for i, message := range next {
		altered[i] = message.Clone()
		altered[i].ID = models.MessageID("other-" + string(rune('a'+i)))
		altered[i].Usage = models.Usage{TotalTokens: uint64(i)}
	}
	fourth, _ := record.Inspect(context.Background(), builder, snapshot(altered), tools)
	if fourth.PrefixHash != second.PrefixHash {
		t.Fatal("runtime fields perturbed the prompt bytes")
	}
	wantBreakpoints := []models.CacheBreakpoint{{After: models.CacheAnchorAfterSystem}, {After: models.CacheAnchorAfterTools}, {After: models.CacheAnchorAfterMessage, Index: len(next) - 1}}
	if len(second.Request.CacheBreakpoints) != 3 {
		t.Fatalf("breakpoints = %+v", second.Request.CacheBreakpoints)
	}
	for i, want := range wantBreakpoints {
		if second.Request.CacheBreakpoints[i] != want {
			t.Fatalf("breakpoint %d = %+v, want %+v", i, second.Request.CacheBreakpoints[i], want)
		}
	}
}

// TestReportAlwaysCarriesTheCeiling: an unknown ceiling is 0 in JSON, not a
// missing key, so a consumer can tell "off" from "not reported".
func TestReportAlwaysCarriesTheCeiling(t *testing.T) {
	t.Parallel()
	for _, ceiling := range []int{0, 9000} {
		encoded, err := json.Marshal(record.Report{CompactCeilingTokens: ceiling})
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]any
		if err := json.Unmarshal(encoded, &fields); err != nil {
			t.Fatal(err)
		}
		got, ok := fields["compact_ceiling_tokens"]
		if !ok || got != float64(ceiling) {
			t.Fatalf("ceiling %d: compact_ceiling_tokens = %v, present %v", ceiling, got, ok)
		}
	}
}

// TestReportCarriesTheParts: for a Context with a Segment, a Tool call and a
// Tool Result, the Report carries a part of each kind, the Segment's under its
// number, and ApproxTokens is their sum.
func TestReportCarriesTheParts(t *testing.T) {
	t.Parallel()
	segment := models.Message{ID: "segment-1-1", Role: models.RoleUser, Parts: []models.ContentPart{{
		Kind: models.ContentKindText, Text: "<segment n=\"1\">\nearlier work\n</segment>",
		Metadata: map[string]string{core.MetaTag: core.TagSegment},
	}}}
	messages := append([]models.Message{segment}, toolConversation()...)
	tools := []models.ToolSpec{{ID: "t", Description: "a tool", InputSchema: []byte(`{"type":"object"}`)}}
	report, err := record.Inspect(context.Background(), core.FullHistoryContext(), snapshot(messages), tools)
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[core.ContextPartKind]string{}
	sum := 0
	for _, part := range report.Parts {
		if part.Tokens <= 0 {
			t.Fatalf("part %+v has no tokens: %+v", part, report.Parts)
		}
		kinds[part.Kind] = part.Name
		sum += part.Tokens
	}
	for _, kind := range []core.ContextPartKind{core.ContextPartKindInstruction, core.ContextPartKindTools, core.ContextPartKindUser,
		core.ContextPartKindReply, core.ContextPartKindToolCall, core.ContextPartKindToolResult} {
		if _, ok := kinds[kind]; !ok {
			t.Fatalf("no %s part: %+v", kind, report.Parts)
		}
	}
	if name, ok := kinds[core.ContextPartKindSegment]; !ok || name != "1" {
		t.Fatalf("segment part named %q, present %v: %+v", name, ok, report.Parts)
	}
	if report.ApproxTokens != sum {
		t.Fatalf("approx_tokens = %d, parts add up to %d", report.ApproxTokens, sum)
	}
}

// TestReportCarriesPartsAlways: a Report with no parts still has the key.
func TestReportCarriesPartsAlways(t *testing.T) {
	t.Parallel()
	encoded, err := json.Marshal(record.Report{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(encoded), `"parts":`) {
		t.Fatalf("parts missing from %s", encoded)
	}
}
