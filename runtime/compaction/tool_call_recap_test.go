package compaction_test

import (
	"strings"
	"testing"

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
