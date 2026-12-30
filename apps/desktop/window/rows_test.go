package window

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/models"
)

// itemsOf makes a conversation's items from words, each an item a minute
// after the one before: user and steer are the person's messages, the first
// starting a Run; think, tool, notice and compact are what they say; way is a
// text a tool call followed and note one its provider labeled commentary;
// text is one that streams, cut one that was cut off, answer an answer; and
// stop is the end of a Run that was stopped.
func itemsOf(words string) []*timeline.Item {
	kinds := map[string]timeline.Item{
		"user":    {Kind: timeline.ItemUser, StartsRun: true},
		"steer":   {Kind: timeline.ItemUser},
		"think":   {Kind: timeline.ItemThinking},
		"tool":    {Kind: timeline.ItemTool, Tool: &timeline.ToolCall{State: timeline.ToolOK}},
		"way":     {Kind: timeline.ItemReply, Phase: models.TextPhaseCommentary},
		"note":    {Kind: timeline.ItemReply, Phase: models.TextPhaseCommentary, Labeled: true},
		"text":    {Kind: timeline.ItemReply, Streaming: true},
		"cut":     {Kind: timeline.ItemReply, CutOff: true},
		"answer":  {Kind: timeline.ItemReply, Phase: models.TextPhaseAnswer},
		"notice":  {Kind: timeline.ItemNotice},
		"compact": {Kind: timeline.ItemCompaction},
		"stop":    {Kind: timeline.ItemRunEnd, Status: core.RunStatusCanceled},
	}
	var out []*timeline.Item
	for i, word := range strings.Fields(words) {
		it := kinds[word]
		it.ID, it.At = word, time.Unix(0, 0).Add(time.Duration(i)*time.Minute)
		out = append(out, &it)
	}
	return out
}

// rowsAs writes rows as words: a run of work as its lines in brackets, with
// "live" in one that goes on and a bar after one that a line parts from the
// reply under it.
func rowsAs(rows []streamRow) string {
	var out []string
	for _, r := range rows {
		if r.kind == rowItem {
			out = append(out, r.item.ID)
			continue
		}
		var lines []string
		for _, it := range r.work {
			lines = append(lines, it.ID)
		}
		if r.live {
			lines = append(lines, "live")
		}
		row := "[" + strings.Join(lines, " ") + "]"
		if r.parted {
			row += " |"
		}
		out = append(out, row)
	}
	return strings.Join(out, " ")
}

// What a Run leaves is its work as one line, and the final reply under it.
// While it goes, what the model said last stands, with the work before it
// folded and the work since under it.
func TestWorkIsOneRowAndTheFinalReplyStands(t *testing.T) {
	for _, c := range []struct {
		name, items, want string
		running           bool
	}{
		{"a question answered", "user answer", "user answer", false},
		{"a Run starts", "user", "user [live]", true},
		{"work goes on", "user think tool", "user [think tool live]", true},
		{"the model speaks", "user tool text", "user [tool] | text", true},
		{"and works on", "user tool way tool", "user [tool] | way [tool live]", true},
		{"and begins a call", "user tool way", "user [tool] | way [live]", true},
		{"and speaks again", "user tool way tool text", "user [tool way tool] | text", true},
		{"a labeled note folds nothing", "user tool note tool", "user [tool note tool live]", true},
		{"the Run ended", "user think tool way tool note answer", "user [think tool way tool note] | answer", false},
		{"a compaction in the work", "user tool compact tool answer", "user [tool compact tool] | answer", false},
		{"a compaction after it", "user tool answer compact user", "user [tool] | answer compact user", false},
		{"a notice before the answer alone", "user notice answer", "user notice answer", false},
		{"a thought alone before the answer", "user think answer", "user [think] | answer", false},
		{"stopped in a call", "user tool way tool stop", "user [tool tool] | way stop", false},
		{"stopped in a reply", "user tool cut notice stop", "user [tool] | cut notice stop", false},
		{"stopped before any word", "user tool stop", "user [tool] stop", false},
		{"and gone on", "user tool cut notice stop user tool answer", "user [tool] | cut notice stop user [tool] | answer", false},
		{"interrupted in a reply", "user tool cut notice steer tool", "user [tool] | cut notice steer [tool live]", true},
		{"a message taken on the way", "user tool way tool steer tool answer", "user [tool way tool] steer [tool] | answer", false},
		{"a stream asked for again", "user tool cut answer", "user [tool cut] | answer", false},
		{"ended with no answer", "user tool way tool", "user [tool tool] | way", false},
		{"ended so before the next", "user tool way tool user answer", "user [tool tool] | way user answer", false},
		{"a reply cut at its limit goes on", "user tool answer notice answer", "user [tool] | answer notice answer", false},
	} {
		if got := rowsAs(streamRows(itemsOf(c.items), timeline.Run{Running: c.running}, nil)); got != c.want {
			t.Errorf("%s: %s\n gives %s\n  want %s", c.name, c.items, got, c.want)
		}
	}
}

// A thought alone before the answer stands as its own line, "Thought for 4s",
// and does not fold under "Worked for"; while it streams, or with other work,
// it folds as all work does.
func TestAThoughtAloneStandsAsItsOwnLine(t *testing.T) {
	for _, c := range []struct {
		items   string
		running bool
		folds   bool
	}{
		{"user think answer", false, false},
		{"user think", true, true},
		{"user think tool answer", false, true},
	} {
		rows := streamRows(itemsOf(c.items), timeline.Run{Running: c.running}, nil)
		if len(rows) < 2 {
			t.Fatalf("%s: %d rows, want the work in a row of its own", c.items, len(rows))
		}
		if got := rows[1].folds(); got != c.folds {
			t.Errorf("%s (running %v): the work folds %v, want %v", c.items, c.running, got, c.folds)
		}
	}
}

// The line of work that is over says how long it took, up to what ended it,
// and not up to the person's next message.
func TestWorkCountsToWhatEndedIt(t *testing.T) {
	for items, want := range map[string]string{
		"user tool tool answer":      "Worked for 2m 00s",
		"user tool tool tool stop":   "Worked for 3m 00s",
		"user tool tool user answer": "Worked for 1m 00s",
	} {
		rows := streamRows(itemsOf(items), timeline.Run{}, nil)
		i := slices.IndexFunc(rows, func(r streamRow) bool { return len(r.work) > 0 })
		if got := workedLabel(rows[i]); got != want {
			t.Errorf("%s: %q, want %q", items, got, want)
		}
	}
}

// What the model waited for its provider and thought before the answer is counted
// into the work, as it was while the time ran.
func TestWorkCountsTheWaitForItsAnswer(t *testing.T) {
	for items, want := range map[string]string{
		"user tool answer":                       "Worked for 2m 24s",
		"user spawnA tool answer":                "Worked for 4m 24s · 1 sub-agent",
		"user spawnA answer reportA tool answer": "Worked for 6m 24s · 1 sub-agent",
	} {
		list := delegatedItems(items)
		list[len(list)-1].Elapsed = 84 * time.Second
		rows := streamRows(list, timeline.Run{}, working("", ""))
		if got := workedLabel(rows[1]); got != want {
			t.Errorf("%s: %q, want %q", items, got, want)
		}
	}
}
