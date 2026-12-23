package compaction_test

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
)

// segmentTool is the read_segment tool of the fixture's Record.
func (f *fixture) segmentTool(arguments string) (string, error) {
	f.t.Helper()
	return readResult(f.t, segmentToolOf(f.rec, f.store, 0), arguments)
}

// withRecap is a Compactor whose Recap a model writes, which closes the whole
// conversation and merges nothing by itself.
func withRecap() compaction.Compactor {
	return compaction.Compactor{
		SegmentBudgetTokens: 1 << 30, Cut: compaction.TailBudget{TailTokens: 1},
		Recap: compaction.ModelRecap{Model: testkit.NewFakeModel(testkit.Text(goodRecap))},
	}
}

// With a Recap the Segment names the tool calls between two messages by one
// ref. The ref lists them, each with the ref of its result, and that one
// returns the call and its result.
func TestWithARecapTheCallsOfAPlaceAreOneRef(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	threeRuns(f)
	mustCompact(t, f.rec, withRecap(), compaction.CompactConfig{}, compaction.WithRecapContext(f.contextOf(nil)))
	text := dump(f.rec.Segments()[0].Messages)
	for _, want := range []string{"2 calls [calls:1.1]", "1 call [calls:1.2]", "3 of 412 failed.", "Retry O-1"} {
		if !strings.Contains(text, want) {
			t.Errorf("the Segment lacks %q:\n%s", want, text)
		}
	}
	for _, left := range []string{"payments.get_batch", "result:c1", "ref msg:"} {
		if strings.Contains(text, left) {
			t.Errorf("the Segment shows %q:\n%s", left, text)
		}
	}
	listed, err := f.read("calls:1.1", 0)
	if err != nil || !strings.Contains(listed, "payments.get_batch {\"batch_id\":\"B-1\"} → ok [result:c1]\nlogs.query {\"order\":\"O-1\"} → error failed [result:c2]") {
		t.Errorf("calls:1.1 = %q, %v", listed, err)
	}
	one, err := f.read("result:c1", 0)
	if err != nil || !strings.Contains(one, "[call payments.get_batch] {\"batch_id\":\"B-1\"}\nTOOLRESULT-c1") {
		t.Errorf("result:c1 = %q, %v", one, err)
	}
	if _, err := f.read("calls:1.9", 0); err == nil || !strings.Contains(err.Error(), "2 groups") {
		t.Errorf("a group the Segment lacks: %v", err)
	}
}

// A merge keeps the user's words, leaves the refs of the replies and the calls,
// which still read, and drops the notices; a later merge does the same.
func TestAMergeKeepsTheUsersWordsAndTheRefs(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	threeRuns(f)
	mustCompact(t, f.rec, withRecap(), compaction.CompactConfig{}, compaction.WithRecapContext(f.contextOf(nil)))
	// The replies are what a merge leaves out, so they are what makes one due.
	long := strings.Repeat("an answer ", 300)
	f.user("r4", "one more question", 60)
	f.commit(models.Message{Role: models.RoleNotice, RunID: "r4", Notice: &models.NoticeInfo{Kind: "note", Source: models.NoticeSourceService},
		Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: "A-PASSING-FACT"}}}, 60)
	f.reply("r4", long, 61)
	mustCompact(t, f.rec, withRecap(), compaction.CompactConfig{}, compaction.WithRecapContext(f.contextOf(nil)))
	if text := dump(f.rec.Segments()[1].Messages); !strings.Contains(text, "A-PASSING-FACT") {
		t.Fatalf("a Segment just closed left its notice out:\n%s", text)
	}
	for round := range 2 {
		if round == 1 {
			f.user("r5", "the last question", 70)
			f.reply("r5", long, 71)
			mustCompact(t, f.rec, withRecap(), compaction.CompactConfig{}, compaction.WithRecapContext(f.contextOf(nil)))
		}
		if result := mustMerge(t, f.rec, mergeConfig{BudgetTokens: 700}); !result.Merged {
			t.Fatalf("round %d: %+v", round, result)
		}
		// The digest after the kept words quotes the start of them.
		text, _, _ := strings.Cut(dump(f.rec.Segments()[0].Messages), "<recap")
		for _, want := range []string{"Some charges in last night's batch failed. Why?", "Retry O-1", "left out: calls:1.1 msg:m05", "left out: calls:1.2 msg:m09"} {
			if strings.Count(text, want) != 1 {
				t.Errorf("round %d: the merged Segment holds %q %d times:\n%s", round, want, strings.Count(text, want), text)
			}
		}
		if strings.Contains(text, "3 of 412 failed.") || strings.Contains(text, "A-PASSING-FACT") {
			t.Errorf("round %d: the merged Segment kept a reply or a notice:\n%s", round, text)
		}
		if got, err := f.read("calls:1.1", 0); err != nil || !strings.Contains(got, "[result:c1]") {
			t.Errorf("round %d: calls:1.1 = %q, %v", round, got, err)
		}
	}
}

// A search looks through every Segment, in any case, and names the ref of each
// message and result that holds the text.
func TestASearchNamesTheRefOfWhatItFinds(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.user("r1", "the code is Birch-4471", 1)
	f.calls("r1", "", 2, nil, `c1 demo.read {"path":"birch.txt"}`)
	f.reply("r1", strings.Repeat("a line with birch\n", 9), 3)
	f.user("r2", "next", 4)
	f.reply("r2", "ok", 5)
	mustCompact(t, f.rec, compaction.Compactor{}, compaction.CompactConfig{})
	got, err := f.segmentTool(`{"find":"BIRCH"}`)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"segment 1 [user] msg:m01: the code is Birch-4471", `segment 1 [call demo.read] result:c1: {"path":"birch.txt"}`, "segment 1 [assistant] more lines in msg:m04"} {
		if !strings.Contains(got, want) {
			t.Errorf("the search lacks %q:\n%s", want, got)
		}
	}
	if strings.Count(got, "a line with birch") != 5 {
		t.Errorf("one message gave %d lines, want 5:\n%s", strings.Count(got, "a line with birch"), got)
	}
	if got, err := f.segmentTool(`{"find":"toolresult-c1","segment":1}`); err != nil || !strings.Contains(got, "segment 1 [tool] result:c1: TOOLRESULT-c1") {
		t.Errorf("a search of one Segment = %q, %v", got, err)
	}
	if got, err := f.segmentTool(`{"find":"no such text"}`); err != nil || !strings.Contains(got, "No line of the segments holds it.") {
		t.Errorf("a search that finds nothing = %q, %v", got, err)
	}
	if _, err := f.segmentTool(`{"find":"birch","segment":7}`); err == nil {
		t.Error("a search of a Segment that is not there did not fail")
	}
}

// Extra whitespace in a log does not push a short line out of the snippet.
func TestSearchClipsOnlyAfterFoldingSpaces(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	gap := strings.Repeat(" ", 400)
	f.user("r1", "Order 42"+gap+"Deliver to Beijing."+gap+"Status: OK", 1)
	f.reply("r1", "ok", 2)
	mustCompact(t, f.rec, withRecap(), compaction.CompactConfig{}, compaction.WithRecapContext(f.contextOf(nil)))
	got, err := f.segmentTool(`{"find":"deliver to"}`)
	if err != nil || !strings.Contains(got, "Order 42 Deliver to Beijing. Status: OK") {
		t.Fatalf("search returned %q, %v", got, err)
	}
}

// A model whose own output limit is above the default keeps it for the Recap,
// since its reasoning counts in the limit.
func TestARecapHasTheModelsOwnOutputLimit(t *testing.T) {
	t.Parallel()
	for own, want := range map[uint32]uint32{0: compaction.DefaultRecapMaxTokens, 64_000: 64_000} {
		f := newFixture(t)
		threeRuns(f)
		fake := testkit.NewFakeModel(testkit.Text(goodRecap))
		mustCompact(t, f.rec, compaction.Compactor{Recap: compaction.ModelRecap{Model: limited{fake, own}}}, compaction.CompactConfig{}, compaction.WithRecapContext(f.contextOf(nil)))
		if sent, _ := fake.LastRequest(); sent.Sampling.MaxTokens != want {
			t.Errorf("a model with the limit %d was sent %d, want %d", own, sent.Sampling.MaxTokens, want)
		}
	}
}

// limited is a model with an output limit of its own.
type limited struct {
	*testkit.FakeModel

	output uint32
}

func (m limited) Config() models.ModelConfig {
	return models.ModelConfig{Sampling: models.Sampling{MaxTokens: m.output}}
}

// The ref identifies the Message, but two similar hits can only be told
// apart at a glance by the labels at the start of their lines.
func TestSearchKeepsTheOpeningAndTheMatchTogether(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	fill := strings.Repeat("收货单 ", 100)
	f.user("r1", "Order 42. "+fill+"Deliver to Beijing. "+fill, 1)
	f.reply("r1", "ok", 2)
	f.user("r2", "Order 57. "+fill+"Deliver to Shanghai. "+fill, 3)
	f.reply("r2", "ok", 4)
	mustCompact(t, f.rec, withRecap(), compaction.CompactConfig{}, compaction.WithRecapContext(f.contextOf(nil)))
	got, err := f.segmentTool(`{"find":"deliver to"}`)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(got, "\n")
	for i, want := range []struct{ prefix, hit string }{
		{"segment 1 [user] msg:m01: Order 42.", "Deliver to Beijing."},
		{"segment 1 [user] msg:m03: Order 57.", "Deliver to Shanghai."},
	} {
		line := lines[i+1]
		_, snippet, _ := strings.Cut(line, ": ")
		if !strings.HasPrefix(line, want.prefix) || !strings.Contains(line, want.hit) || strings.Count(line, "…") != 2 || len(snippet) > 300 || !utf8.ValidString(line) {
			t.Errorf("hit %d = %q (%d bytes)", i, line, len(snippet))
		}
	}
}

func TestSearchClipsInOriginalBytes(t *testing.T) {
	t.Parallel()
	// Lowercasing the Kelvin sign shrinks three bytes to one.
	for _, tc := range []struct{ name, body, want string }{
		{"case folding", strings.Repeat("K", 180) + "Depot 38", "Depot 38"},
		{"near start", "Depot 38 " + strings.Repeat("界", 150), "Depot 38"},
		{"long match", strings.Repeat("界", 120) + strings.Repeat("量", 99) + "abc", strings.Repeat("量", 99)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			f.user("r1", tc.body, 1)
			f.reply("r1", "ok", 2)
			mustCompact(t, f.rec, withRecap(), compaction.CompactConfig{}, compaction.WithRecapContext(f.contextOf(nil)))
			got, err := f.segmentTool(`{"find":"` + tc.want + `"}`)
			if err != nil {
				t.Fatal(err)
			}
			_, snippet, _ := strings.Cut(strings.Split(got, "\n")[1], ": ")
			if !strings.Contains(snippet, tc.want) || len(snippet) > 300 || !utf8.ValidString(snippet) {
				t.Fatalf("snippet of %d bytes: %q", len(snippet), snippet)
			}
		})
	}
}

// Both occurrences look alike after whitespace is folded. Only the second
// matches the literal search and its detail must stay visible.
func TestSearchClipsAroundTheOriginalMatch(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.user("r1", "a b "+strings.Repeat("x", 320)+" a\tb ERROR-42", 1)
	f.reply("r1", "ok", 2)
	mustCompact(t, f.rec, withRecap(), compaction.CompactConfig{}, compaction.WithRecapContext(f.contextOf(nil)))
	got, err := f.segmentTool(`{"find":"a\tb"}`)
	if err != nil || !strings.Contains(got, "a b ERROR-42") {
		t.Fatalf("search returned %q, %v", got, err)
	}
}
