package compaction_test

import (
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
)

// recapRun is one Run whose calls carry tool call recaps, but for one call
// that has none and one whose tool call recap is not text.
func recapRun(f *fixture) {
	f.user("r1", "Why does the gateway give up so soon?", 1)
	f.calls("r1", "", 2, map[string]models.ToolResultStatus{"c3": models.ToolResultStatusBlocked},
		`c1 bash {"command":"grep -n retry gateway.yaml","tool_call_recap":"find where the gateway retries"}`,
		`c2 read {"path":"gateway/retry.go"}`,
		`c3 edit {"tool_call_recap":"raise the retry limit to 5","path":"gateway.yaml","old":"<2>","new":"5"}`,
		`c4 web.fetch {"tool_call_recap":7,"url":"https://example.com"}`)
	f.reply("r1", "It retried twice.", 3)
	f.user("r2", "thanks", 4)
	f.reply("r2", "welcome", 5)
}

// With a Recap a Segment writes a line only for a call with a tool call recap,
// by its tool call recap, and counts the others by the ref of their group.
func TestASegmentWithARecapKeepsTheToolCallRecaps(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	recapRun(f)
	mustCompact(t, f.rec, withRecap(), compaction.CompactConfig{}, compaction.WithRecapContext(f.contextOf(nil)))
	segment := f.rec.Segments()[0]
	text := dump(segment.Messages)
	for _, want := range []string{
		"2 calls [calls:1.1]",
		"10:02 bash find where the gateway retries → ok [result:c1]",
		"10:02 edit raise the retry limit to 5 → error blocked [result:c3]",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the Segment lacks %q:\n%s", want, text)
		}
	}
	for _, left := range []string{"grep -n", "gateway/retry.go", "example.com"} {
		if strings.Contains(text, left) {
			t.Errorf("the Segment quotes the arguments %q:\n%s", left, text)
		}
	}
	first := segment.ToolCalls[0]
	if first.ToolCallRecap != "find where the gateway retries" || first.Args != `{"command":"grep -n retry gateway.yaml"}` {
		t.Errorf("first line = %+v, want its tool call recap apart from its arguments", first)
	}
	listed, err := f.read("calls:1.1", 0)
	if err != nil || !strings.Contains(listed, `bash find where the gateway retries {"command":"grep -n retry gateway.yaml"} → ok [result:c1]`) {
		t.Errorf("calls:1.1 = %q, %v", listed, err)
	}
}

// With no Recap every call keeps its line, and a tool call recap comes before
// the arguments, which no longer hold it. One that is not text stays an
// argument.
func TestASegmentWithNoRecapWritesTheToolCallRecapBeforeTheArguments(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	recapRun(f)
	mustCompact(t, f.rec, compaction.Compactor{}, compaction.CompactConfig{})
	text := dump(f.rec.Segments()[0].Messages)
	for _, want := range []string{
		`10:02 bash find where the gateway retries {"command":"grep -n retry gateway.yaml"} → ok [result:c1]`,
		`10:02 read {"path":"gateway/retry.go"} → ok [result:c2]`,
		`10:02 edit raise the retry limit to 5 {"new":"5","old":"<2>","path":"gateway.yaml"} → error blocked [result:c3]`,
		`10:02 web.fetch {"tool_call_recap":7,"url":"https://example.com"} → ok [result:c4]`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the Segment lacks %q:\n%s", want, text)
		}
	}
}

// longRecap is a Recap that leaves a Segment of a few hundred tokens out of
// room.
var longRecap = "## What happened\n- " + strings.Repeat("the gateway gave up early; ", 40)

// A Segment that runs out of room keeps the groups of calls that show a tool
// call recap, whole, before the user's older words: what each call was for
// stays when the Recap fills the Segment.
func TestASegmentOutOfRoomKeepsTheToolCallRecaps(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	recapRun(f)
	segment, err := compaction.CodeSegments{}.Build(f.rec.Messages(), compaction.SegmentInfo{Number: 1, Recap: longRecap, BudgetTokens: 100})
	if err != nil {
		t.Fatal(err)
	}
	text := dump(segment.Messages)
	for _, want := range []string{"bash find where the gateway retries", "edit raise the retry limit to 5"} {
		if !strings.Contains(text, want) {
			t.Errorf("the Segment out of room lost the call line %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "Why does the gateway give up so soon?") {
		t.Errorf("the Segment kept the user's older words before the call lines:\n%s", text)
	}
}

// A Segment out of room with no tool call recap to keep names its older
// replies and groups of calls on one "left out" line.
func TestASegmentOutOfRoomNamesWhatItLeftOutOnOneLine(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.user("r1", "Why does the gateway give up so soon?", 1)
	f.calls("r1", "", 2, nil, `c1 read {"path":"gateway/retry.go"}`)
	f.reply("r1", strings.Repeat("It retried twice. ", 20), 3)
	f.user("r2", "thanks", 4)
	f.reply("r2", "welcome", 5)
	segment, err := compaction.CodeSegments{}.Build(f.rec.Messages(), compaction.SegmentInfo{Number: 1, Recap: longRecap, BudgetTokens: 400})
	if err != nil {
		t.Fatal(err)
	}
	text := dump(segment.Messages)
	if strings.Count(text, "left out:") != 1 || !strings.Contains(text, "left out: calls:1.1 msg:") {
		t.Errorf("the Segment does not name its reply and its calls on one left-out line:\n%s", text)
	}
}

// A merge keeps the groups of calls that show a tool call recap first, within
// its quarter of the budget, and the user's words in the room they leave.
func TestAMergeKeepsTheToolCallRecapsFirst(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	recapRun(f)
	mustCompact(t, f.rec, withRecap(), compaction.CompactConfig{}, compaction.WithRecapContext(f.contextOf(nil)))
	f.user("r3", strings.Repeat("a long question ", 20), 60)
	f.reply("r3", strings.Repeat("an answer ", 300), 61)
	mustCompact(t, f.rec, withRecap(), compaction.CompactConfig{}, compaction.WithRecapContext(f.contextOf(nil)))
	if result := mustMerge(t, f.rec, mergeConfig{BudgetTokens: 240}); !result.Merged {
		t.Fatalf("no merge: %+v", result)
	}
	merged, _, _ := strings.Cut(dump(f.rec.Segments()[0].Messages), "<recap")
	for _, want := range []string{"bash find where the gateway retries", "edit raise the retry limit to 5"} {
		if !strings.Contains(merged, want) {
			t.Errorf("the merge lost the call line %q:\n%s", want, merged)
		}
	}
	if strings.Contains(merged, "a long question") {
		t.Errorf("the merge kept words past its quarter of the budget:\n%s", merged)
	}
}

// A group of calls that a full Segment kept for its tool call recap, among
// the user's older words, outlasts the merge of that Segment.
func TestAMergeKeepsTheToolCallRecapsOfAFullSegment(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.user("r1", "Why does the gateway give up so soon?", 1)
	f.calls("r1", "", 2, nil, `c1 bash {"command":"grep -n retry gateway.yaml","tool_call_recap":"find where the gateway retries"}`)
	f.reply("r1", strings.Repeat("It retried twice. ", 30), 3)
	f.user("r2", "thanks", 4)
	f.reply("r2", "welcome", 5)
	full := compaction.Compactor{SegmentBudgetTokens: 800, Cut: compaction.TailBudget{TailTokens: 1},
		Recap: compaction.ModelRecap{Model: testkit.NewFakeModel(testkit.Text(longRecap))}}
	mustCompact(t, f.rec, full, compaction.CompactConfig{}, compaction.WithRecapContext(f.contextOf(nil)))
	first := dump(f.rec.Segments()[0].Messages)
	if !strings.Contains(first, "The newest messages are word for word") || !strings.Contains(first, "find where the gateway retries") {
		t.Fatalf("Segment 1 is not out of room with its call line kept:\n%s", first)
	}
	f.user("r3", "one more question", 60)
	f.reply("r3", strings.Repeat("an answer ", 300), 61)
	mustCompact(t, f.rec, withRecap(), compaction.CompactConfig{}, compaction.WithRecapContext(f.contextOf(nil)))
	if result := mustMerge(t, f.rec, mergeConfig{BudgetTokens: 700}); !result.Merged {
		t.Fatalf("no merge: %+v", result)
	}
	if merged, _, _ := strings.Cut(dump(f.rec.Segments()[0].Messages), "<recap"); !strings.Contains(merged, "bash find where the gateway retries") {
		t.Errorf("the merge lost the call line Segment 1 kept:\n%s", merged)
	}
}
