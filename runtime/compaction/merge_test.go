package compaction_test

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"

	"github.com/jinhuang712/gotato/core"
)

// numberedRecap writes a Recap that names its Segment, so a test can tell the
// Recaps of a merge apart.
type numberedRecap struct{}

func (numberedRecap) Name() string                                         { return "numbered" }
func (w numberedRecap) WithAgentModel(models.Model) compaction.RecapWriter { return w }
func (numberedRecap) Validate() error                                      { return nil }
func (numberedRecap) WriteRecap(_ context.Context, request compaction.RecapRequest) (models.Message, error) {
	return models.AssistantMessage(fmt.Sprintf("## What happened\n- RECAP-OF-SEGMENT-%d\n## Key facts\n- ID-%d-KEPT", request.Segment, request.Segment)), nil
}

func bytesOf(t *testing.T, messages []models.Message) string {
	t.Helper()
	encoded, err := json.Marshal(messages)
	if err != nil {
		t.Fatal(err)
	}
	return string(encoded)
}

// The Segments pass their budget: the oldest merge until the Segments left fit
// in half of it, into one merged Segment that opens the Context and names the
// range it stands for. The Segments left and the tail keep their bytes.
func TestTheOldestSegmentsMergeDownToHalfTheBudget(t *testing.T) {
	t.Parallel()
	f := segmentsFixture(t, 6, nil)
	before := f.rec.Segments()
	perSegment, total := sizes(before)
	budget := total - 10
	keptBytes := make([]string, len(before))
	for i, segment := range before {
		keptBytes[i] = bytesOf(t, segment.Messages)
	}
	tailBefore := bytesOf(t, f.rec.Tail())

	result := mustMerge(t, f.rec, mergeConfig{BudgetTokens: budget})
	if !result.Merged || result.Reason != "" || result.BudgetTokens != budget || result.SegmentTokens != total || result.Recap != "digest" {
		t.Fatalf("result = %+v", result)
	}
	count := len(result.Replaced)
	if count < 2 || !reflect.DeepEqual(result.Replaced, []int{1, 2, 3, 4, 5, 6}[:count]) || result.Segment != 7 {
		t.Fatalf("merged Segment %d stands for %v, want the oldest 2 or more", result.Segment, result.Replaced)
	}
	// The Segments left fit in half the budget, and one more would not.
	left := 0
	for _, n := range perSegment[count:] {
		left += n
	}
	if left > budget/2 || (count > 2 && left+perSegment[count-1] <= budget/2) {
		t.Fatalf("%d Segments left hold %d tokens; half the budget is %d, and the oldest taken weigh %d", len(before)-count, left, budget/2, perSegment[count-1])
	}

	segments := f.rec.Segments()
	if len(segments) != 1+len(before)-count || segments[0].Number != 7 || !reflect.DeepEqual(segments[0].Numbers(), result.Replaced) {
		t.Fatalf("Segments after the merge = %d, first %d standing for %v", len(segments), segments[0].Number, segments[0].Numbers())
	}
	for i, segment := range segments[1:] {
		if got := bytesOf(t, segment.Messages); got != keptBytes[count+i] || segment.Number != count+i+1 {
			t.Errorf("Segment %d changed when the oldest were merged", segment.Number)
		}
	}
	if got := bytesOf(t, f.rec.Tail()); got != tailBefore {
		t.Errorf("the tail changed:\n got %s\nwant %s", got, tailBefore)
	}

	// One merged Segment opens the Context, in tags that carry its range.
	label := fmt.Sprintf("1-%d", count)
	opening := dump(segments[0].Messages)
	for _, want := range []string{
		`<segment n="` + label + `" from="2026-10-19T10:`, `<recap n="` + label + `">`, "## What happened", "question 1:",
		"read_segment(n) returns each of them in full, for n in " + label,
	} {
		if !strings.Contains(opening, want) {
			t.Errorf("the merged Segment lacks %q:\n%s", want, opening)
		}
	}
	if first := models.TextOf(f.rec.Messages()[0]); !strings.HasPrefix(first, "<segment n=\""+label+"\"") {
		t.Errorf("the Context opens with %q", first)
	}
	if _, err := compaction.ValidateRecap(segments[0].Recap); err != nil {
		t.Errorf("the digest does not pass the Recap rules: %v", err)
	}

	// The merge is recorded, once, as its own Checkpoint.
	records := f.rec.Compactions()
	last := records[len(records)-1]
	if last.Segment != 7 || !reflect.DeepEqual(last.Merged, result.Replaced) || last.Recap != "digest" || last.TokensAfter >= last.TokensBefore {
		t.Errorf("compaction record = %+v", last)
	}
	if got := whyOf(f.rec); len(got) != 7 || got[6] != core.CompactionWhyPastBudget {
		t.Errorf("compaction reasons = %v, want the 6 on_demand closings and past_budget", got)
	}

	// Another instance loads the same Context.
	reloaded := f.reload()
	if bytesOf(t, reloaded.Messages()) != bytesOf(t, f.rec.Messages()) || reloaded.NextSegment() != 8 {
		t.Fatalf("the reloaded Session builds another Context, or numbers the next Segment %d", reloaded.NextSegment())
	}
}

func TestMergeCheckpointCarriesTheSavedTokenRate(t *testing.T) {
	t.Parallel()
	f := segmentsFixture(t, 1, nil)
	compactCountedStretch(t, f)
	merge := mustMerge(t, f.rec, mergeConfig{BudgetTokens: 100})
	if !merge.Merged {
		t.Fatalf("merge = %+v, want the two Segments merged", merge)
	}
	if history := f.reload().Compactions(); len(history) != 3 || history[2].Segment != merge.Segment || history[2].TokenRate != countedTokenRate {
		t.Fatalf("checkpoint history = %+v, want merged Segment %d with rate %v", history, merge.Segment, countedTokenRate)
	}
}

// The Context holds at most one merged Segment, always first. The next merge
// takes it with the oldest Segments after it, and writes one Recap for them
// all, so only the far end is a summary of a summary.
func TestTheNextMergeTakesTheMergedSegmentWithTheOldestAfterIt(t *testing.T) {
	t.Parallel()
	f := segmentsFixture(t, 6, numberedRecap{})
	_, total := sizes(f.rec.Segments())
	first := mustMerge(t, f.rec, mergeConfig{BudgetTokens: total - 10})
	if !first.Merged {
		t.Fatalf("first merge: %+v", first)
	}
	// More conversation, closed into two more Segments.
	for i := 7; i <= 8; i++ {
		run := fmt.Sprintf("r%d", i)
		f.user(run, fmt.Sprintf("question %d: %s", i, strings.Repeat("x", 800)), i*10)
		f.reply(run, fmt.Sprintf("answer %d: %s", i, strings.Repeat("y", 800)), i*10+1)
		f.compact(ownSegment(numberedRecap{}))
	}
	_, total = sizes(f.rec.Segments())
	second := mustMerge(t, f.rec, mergeConfig{BudgetTokens: total - 10})
	if !second.Merged || len(second.Replaced) <= len(first.Replaced) || second.Replaced[0] != 1 {
		t.Fatalf("second merge: %+v", second)
	}
	merged := 0
	for _, segment := range f.rec.Segments() {
		if len(segment.Merged) > 0 {
			merged++
		}
	}
	segments := f.rec.Segments()
	if merged != 1 || len(segments[0].Merged) == 0 {
		t.Fatalf("%d merged Segments, the first merged: %v; want exactly one, first", merged, len(segments[0].Merged) > 0)
	}
	label := fmt.Sprintf("1-%d", len(second.Replaced))
	if !strings.Contains(dump(segments[0].Messages), `<segment n="`+label+`"`) {
		t.Errorf("the second merged Segment is not named %s:\n%s", label, dump(segments[0].Messages))
	}
	// The digest of the second merge holds the first one's, shortened.
	if recap := segments[0].Recap; !strings.Contains(recap, "merged earlier") {
		t.Errorf("the second digest does not carry the first:\n%s", recap)
	}
	reloaded := f.reload()
	if bytesOf(t, reloaded.Messages()) != bytesOf(t, f.rec.Messages()) {
		t.Error("another instance builds another Context after two merges")
	}
}

// With no model Recap a merge writes a digest by code: for each Segment its
// times, the start of the user's words and its tool calls counted by tool,
// under the one heading every Recap needs. It is the same for any writer that
// cannot write a merge, and it is deterministic.
func TestAMergeWithoutAModelWritesADigestByCode(t *testing.T) {
	t.Parallel()
	var digests []string
	for _, writer := range []compaction.RecapWriter{nil, compaction.TruncateRecap{}} {
		f := newFixture(t)
		threeRuns(f)
		mustCompact(t, f.rec, ownSegment(nil), compaction.CompactConfig{})
		f.user("r4", "one more question about O-2", 90)
		f.reply("r4", "an answer", 91)
		mustCompact(t, f.rec, ownSegment(nil), compaction.CompactConfig{})
		result := mustMerge(t, f.rec, mergeConfig{BudgetTokens: 1, Recap: writer})
		if !result.Merged || result.Recap != "digest" || result.RecapUsage != nil {
			t.Fatalf("%T: result = %+v", writer, result)
		}
		digests = append(digests, f.rec.Segments()[0].Recap)
	}
	digest := digests[0]
	for _, want := range []string{
		"## What happened",
		`- Segment 1, 2026-10-19 10:01 to 2026-10-19 10:51: the user wrote "Some charges in last night's batch failed. Why?" / "Retry O-1" / "thanks".`,
		"3 tool calls: logs.query ×1, payments.get_batch ×1, payments.retry ×1.",
		`- Segment 2, 2026-10-19 11:30 to 2026-10-19 11:31: the user wrote "one more question about O-2".`,
	} {
		if !strings.Contains(digest, want) {
			t.Errorf("the digest lacks %q:\n%s", want, digest)
		}
	}
	if _, err := compaction.ValidateRecap(digest); err != nil {
		t.Errorf("the digest does not pass the Recap rules: %v", err)
	}
	for i, other := range digests[1:] {
		if other != digest {
			t.Errorf("writer %d wrote another digest:\n%s", i+1, other)
		}
	}
	if len(digest) > 4200 {
		t.Errorf("the digest holds %d bytes", len(digest))
	}
}

// A digest never grows past its size: the oldest lines are dropped, and it says so.
func TestADigestIsCutByDroppingTheOldestLines(t *testing.T) {
	t.Parallel()
	var segments []core.Segment
	for i := 1; i <= 40; i++ {
		segment := core.Segment{Number: i, Messages: []models.Message{models.UserMessage(fmt.Sprintf("question %d %s", i, strings.Repeat("z", 400)))}}
		segments = append(segments, segment)
	}
	digest := compaction.MergeDigest(segments, nil)
	if len(digest) > 4200 || !strings.Contains(digest, "earlier lines left out") || strings.Contains(digest, "question 1 z") || !strings.Contains(digest, "- Segment 40:") {
		t.Fatalf("digest of %d bytes:\n%s", len(digest), digest)
	}
}

// The digest's size is in bytes, as its constant says: CJK text, three bytes a
// rune, drops lines by their bytes, and the last cut never splits a rune.
func TestADigestOfCJKTextHoldsItsByteSize(t *testing.T) {
	t.Parallel()
	var segments []core.Segment
	for i := 1; i <= 40; i++ {
		text := strings.Repeat("你好世界", 100)
		segments = append(segments, core.Segment{Number: i, Messages: []models.Message{models.UserMessage(text)}})
	}
	digest := compaction.MergeDigest(segments, nil)
	if len(digest) > 4200 || !utf8.ValidString(digest) || !strings.Contains(digest, "earlier lines left out") || !strings.Contains(digest, "- Segment 40:") {
		t.Fatalf("digest of %d bytes, %d runes, valid UTF-8 %v", len(digest), utf8.RuneCountInString(digest), utf8.ValidString(digest))
	}
	// One Segment alone, never dropped, is still cut to the size.
	one := compaction.MergeDigest([]core.Segment{{Number: 1, Recap: "## What happened\n- " + strings.Repeat("你", 5000), Merged: []core.MergedSegment{{Number: 1}, {Number: 2}}}}, nil)
	if len(one) > 4200 || !utf8.ValidString(one) {
		t.Fatalf("one merged Segment: %d bytes, valid UTF-8 %v", len(one), utf8.ValidString(one))
	}
}

// Under their budget the Segments are left alone, and fewer than two cannot merge.
func TestSegmentsUnderTheirBudgetOrAloneAreNotMerged(t *testing.T) {
	t.Parallel()
	f := segmentsFixture(t, 3, nil)
	_, total := sizes(f.rec.Segments())
	before := bytesOf(t, f.rec.Messages())
	events := len(f.rec.Events())
	if result := mustMerge(t, f.rec, mergeConfig{BudgetTokens: total}); result.Merged || result.Reason != compaction.MergeReasonUnderBudget {
		t.Errorf("at the budget: %+v", result)
	}
	if result := mustMerge(t, f.rec, mergeConfig{CeilingTokens: total * 4}); result.Merged || result.Reason != compaction.MergeReasonUnderBudget || result.BudgetTokens != total {
		t.Errorf("under a quarter of the ceiling: %+v", result)
	}
	if bytesOf(t, f.rec.Messages()) != before || len(f.rec.Events()) != events {
		t.Error("a merge that did nothing changed the Record")
	}

	one := segmentsFixture(t, 1, nil)
	if result := mustMerge(t, one.rec, mergeConfig{BudgetTokens: 1}); result.Merged || result.Reason != compaction.MergeReasonNothingToMerge {
		t.Errorf("one Segment: %+v", result)
	}
	if none := newFixture(t); mustMerge(t, none.rec, mergeConfig{BudgetTokens: 1}).Merged {
		t.Error("a Record with no Segment was merged")
	}
}

// The budget is an eighth of what the ceiling leaves once the tail and what the
// model reads again are in, 50K at most, or a default with no ceiling. It holds
// two Recaps, and is a quarter of a ceiling too small for them.
func TestTheSegmentsBudgetIsAShareOfTheFreeRoomOrADefault(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		policy compaction.CompactPolicy
		want   int
	}{
		{"no window, no ceiling", compaction.CompactPolicy{}, 32000},
		{"a 200K window", compaction.CompactPolicy{WindowTokens: 200_000}, 16_000},
		{"a 1M window", compaction.CompactPolicy{WindowTokens: 1_000_000}, 50_000},
		{"a 1M window with a soft ceiling", compaction.CompactPolicy{WindowTokens: 1_000_000, SoftCeilingTokens: 400_000}, 43_500},
		{"a price tier at 100K", compaction.CompactPolicy{WindowTokens: 1_000_000, SoftCeilingTokens: 100_000}, 6000},
		{"a ceiling", compaction.CompactPolicy{CeilingTokens: 60_000}, 4000},
		{"a negative ceiling is no ceiling", compaction.CompactPolicy{WindowTokens: 200_000, CeilingTokens: -1}, 32000},
		{"a budget of its own", compaction.CompactPolicy{CeilingTokens: 60_000, SegmentBudgetTokens: 5000}, 5000},
	} {
		if got := tc.policy.EffectiveBudget(); got != tc.want {
			t.Errorf("%s: budget = %d, want %d", tc.name, got, tc.want)
		}
	}
	if compaction.SegmentsBudget(0) != 32000 || compaction.SegmentsBudget(1000) != 250 {
		t.Error("SegmentsBudget is not a quarter of a small ceiling, or lacks a default")
	}
}

// A compaction that pushes the Segments past their budget merges the oldest in
// the same call, and says so.
func TestACompactionThatPassesTheBudgetMergesTheOldest(t *testing.T) {
	t.Parallel()
	f := segmentsFixture(t, 4, nil)
	_, total := sizes(f.rec.Segments())
	f.user("r5", "question 5: "+strings.Repeat("x", 800), 90)
	f.reply("r5", "answer 5: "+strings.Repeat("y", 800), 91)
	result := mustCompact(t, f.rec, compaction.Compactor{SegmentBudgetTokens: total, Cut: compaction.TailBudget{TailTokens: 1}}, compaction.CompactConfig{})
	if !result.Replaced || result.Merge == nil || !result.Merge.Merged || result.Merge.Replaced[0] != 1 {
		t.Fatalf("result = %+v, merge %+v", result, result.Merge)
	}
	if got := f.rec.Segments(); len(got[0].Merged) == 0 || got[0].Number != 6 {
		t.Fatalf("the Context opens with Segment %d, merged %v", got[0].Number, got[0].Merged)
	}
	if result.TokensAfter != compaction.EstimateTokens(f.rec.Messages()) || result.MessagesAfter != f.rec.Len() {
		t.Errorf("the result counts the Context before the merge: %d tokens, %d Messages", result.TokensAfter, result.MessagesAfter)
	}
	// Within the budget nothing merges, and the result has no merge.
	f = segmentsFixture(t, 2, nil)
	if result := mustCompact(t, f.rec, compaction.Compactor{Cut: compaction.TailBudget{TailTokens: 1}}, compaction.CompactConfig{}); result.Merge != nil {
		t.Errorf("a compaction within the budget merged: %+v", result.Merge)
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
