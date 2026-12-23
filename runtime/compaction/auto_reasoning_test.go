package compaction_test

import (
	"context"
	"testing"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
	"github.com/jinhuang712/gotato/runtime/record"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/runtime/store"
)

func thinking(label string) models.ContentPart {
	return models.ContentPart{Kind: models.ContentKindReasoning, Text: "think-" + label, Signature: []byte(`{"type":"thinking","signature":"sig-` + label + `"}`)}
}

// reasoningSession holds two Rounds whose replies all carry reasoning. A
// compaction that keeps the last four Messages keeps the second Round.
func reasoningSession(t *testing.T) *record.Record {
	t.Helper()
	call := models.Message{Role: models.RoleAssistant, Parts: []models.ContentPart{thinking("r2")},
		ToolCalls: []models.ToolCall{{ID: "c1", ToolID: "t", Arguments: []byte(`{}`)}}, StopReason: models.StopReasonToolCalls}
	result := models.Message{Role: models.RoleToolResult, ToolResult: &models.ToolResult{CallID: "c1", Status: models.ToolResultStatusOK},
		Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: "done"}}}
	answer := func(label, text string) models.Message {
		return models.Message{Role: models.RoleAssistant, Parts: []models.ContentPart{thinking(label), {Kind: models.ContentKindText, Text: text}}, StopReason: models.StopReasonEndTurn}
	}
	s := record.New()
	for _, message := range []models.Message{
		models.UserMessage("u1"), answer("r1", "a1"),
		models.UserMessage("u2"), call, result, answer("r3", "a2"),
	} {
		if err := s.Append(message); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

func reasoningParts(messages []models.Message) int {
	count := 0
	for _, message := range messages {
		for _, part := range message.Parts {
			if part.Kind == models.ContentKindReasoning {
				count++
			}
		}
	}
	return count
}

// The summary replaces the prefix the kept replies' reasoning was written
// under. A provider that checks that prefix (Claude) may refuse the
// reasoning, and one that is sent only the current Round's reasoning (Claude,
// OpenAI) never needs it again, so the Checkpoint leaves it out. Without
// DropReasoning, as for DeepSeek, which needs every reasoning artifact back,
// it stays.
func TestCompactLeavesTheReasoningOutOfTheKeptMessagesWhenAsked(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, drop := range []bool{false, true} {
		st := store.NewMemoryStore()
		s := reasoningSession(t)
		writer, err := store.CreateWriter(ctx, st, s, "test")
		if err != nil {
			t.Fatal(err)
		}
		result, err := compaction.Compact(ctx, writer.Record(), compaction.Compactor{DropReasoning: drop}, compaction.CompactConfig{KeepMessages: 4})
		if err != nil {
			t.Fatal(err)
		}
		if err := writer.Release(ctx); err != nil {
			t.Fatal(err)
		}
		if !result.Replaced {
			t.Fatalf("drop=%v: nothing was compacted", drop)
		}
		kept := s.Tail()
		want := 2
		if drop {
			want = 0
		}
		if got := reasoningParts(kept); got != want {
			t.Errorf("drop=%v: the kept Messages hold %d reasoning Parts, want %d", drop, got, want)
		}
		last := kept[len(kept)-1]
		if models.TextOf(last) != "a2" || len(kept) != 4 || len(kept[1].ToolCalls) != 1 {
			t.Errorf("drop=%v: compaction changed more than the reasoning: %+v", drop, kept)
		}
		reloaded, err := store.Open(ctx, st, s.ID())
		if err != nil {
			t.Fatal(err)
		}
		if got := reasoningParts(reloaded.Messages()); got != want {
			t.Errorf("drop=%v: after a reload the kept Messages hold %d reasoning Parts, want %d", drop, got, want)
		}
	}
}

func TestAutoCompactLeavesTheReasoningOutWhenItsPolicySays(t *testing.T) {
	t.Parallel()
	s := reasoningSession(t)
	auto := compaction.AutoCompact(s, compaction.Compactor{CeilingTokens: 1, DropReasoning: true})
	// A ceiling of one token is never met again, so the Run would end; the
	// compaction itself is what this checks.
	prepared, err := auto.PrepareTurn(context.Background(), core.PendingTurn{RunID: "r", Turn: 2})
	if !models.IsCode(err, models.CodeLimitExceeded) || !prepared.Changed {
		t.Fatalf("prepared = %+v, err = %v", prepared, err)
	}
	if _, runs := auto.Last(); runs != 1 {
		t.Fatalf("auto compactions = %d, want 1", runs)
	}
	if got := reasoningParts(s.Tail()); got != 0 {
		t.Fatalf("the kept Messages hold %d reasoning Parts, want 0", got)
	}
}
