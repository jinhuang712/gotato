package compaction_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"

	"github.com/jinhuang712/gotato/runtime/store"

	"github.com/jinhuang712/gotato/core"
)

// read runs read_result on ref against the fixture's Record and store.
func (f *fixture) read(ref string, page int) (string, error) {
	f.t.Helper()
	tool := resultToolOf(f.rec, f.store, 0)
	return readResult(f.t, tool, fmt.Sprintf(`{"ref":%q,"page":%d}`, ref, page))
}

// A Segment names each tool result and each kept message by a ref, and the
// read tool returns the original text, also of a result that was never
// spilled and of a reply the Segment cut.
func TestASegmentCarriesRefsThatReadBackTheOriginals(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	threeRuns(f)
	mustCompact(t, f.rec, compaction.Compactor{}, compaction.CompactConfig{})
	text := dump(f.rec.Segments()[0].Messages)
	for _, want := range []string{"→ ok [result:c1]", "→ error failed [result:c2]", "ref msg:m01"} {
		if !strings.Contains(text, want) {
			t.Errorf("the Segment lacks %q:\n%s", want, text)
		}
	}
	// The Segment has no tool result, yet the ref reads it back from the Record.
	got, err := f.read("result:c1", 0)
	if err != nil || !strings.Contains(got, "TOOLRESULT-c1") || !strings.HasPrefix(got, "Result result:c1,") {
		t.Errorf("result:c1 = %q, %v", got, err)
	}
	got, err = f.read("msg:m01", 0)
	if err != nil || !strings.Contains(got, "Some charges in last night's batch failed. Why?") || !strings.Contains(got, "Message (user)") {
		t.Errorf("msg:m01 = %q, %v", got, err)
	}
	// Reasoning is not read back.
	if got, _ := f.read("msg:m02", 0); strings.Contains(got, "THINKING") {
		t.Errorf("msg:m02 = %q", got)
	}
	if _, err := f.read("msg:nope", 0); err == nil {
		t.Error("a ref of no message did not fail")
	}
}

// A result under one page is never spilled; its ref still reads it exactly,
// page by page, and a message cut in the Segment reads back whole.
func TestARefReadsAnUnspilledResultAndACutMessageWhole(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.user("r1", "go", 1)
	call := models.Message{Role: models.RoleAssistant, RunID: "r1", StopReason: models.StopReasonToolCalls,
		ToolCalls: []models.ToolCall{{ID: "big1", ToolID: "demo.read", Arguments: []byte(`{}`)}}}
	f.commit(call, 2)
	body := bigBody(compaction.DefaultPageBytes - 1000) // under one page: not spilled
	f.commit(models.Message{Role: models.RoleToolResult, RunID: "r1", ToolResult: &models.ToolResult{CallID: "big1", Status: models.ToolResultStatusOK},
		Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: body}}}, 3)
	long := strings.Repeat("word ", 5000) // 25000 bytes, past the 4000 a Segment keeps whole
	f.commit(func() models.Message {
		m := models.AssistantMessage(long)
		m.RunID, m.StopReason, m.ID = "r1", models.StopReasonEndTurn, "final1"
		return m
	}(), 4)
	f.user("r2", "next", 5)
	f.reply("r2", "ok", 6)
	f.user("r3", "last", 7)
	f.reply("r3", "bye", 8)
	mustCompact(t, f.rec, compaction.Compactor{}, compaction.CompactConfig{})
	if text := dump(f.rec.Segments()[0].Messages); !strings.Contains(text, "[result:big1]") || !strings.Contains(text, "ref msg:final1") {
		t.Fatalf("Segment = %s", text)
	}
	// The Segment shows neither the call nor its result, so the ref returns both.
	whole := "[call demo.read] {}\n" + body
	var got strings.Builder
	for page := 1; ; page++ {
		out, err := f.read("result:big1", page)
		if err != nil {
			t.Fatal(err)
		}
		head, rest, _ := strings.Cut(out, "\n")
		if !strings.HasPrefix(head, fmt.Sprintf("Result result:big1, %d bytes.", len(whole))) {
			t.Fatalf("head = %q", head)
		}
		before, _, ok := strings.CutLast(rest, "\nMore: ")
		if !ok {
			got.WriteString(strings.TrimSuffix(rest, "\nEnd of result:big1."))
			break
		}
		got.WriteString(before + "\n")
	}
	if strings.TrimRight(got.String(), "\n") != strings.TrimRight(whole, "\n") {
		t.Errorf("the pages hold %d bytes, the call and its result %d", got.Len(), len(whole))
	}
	out, err := f.read("msg:final1", 1)
	if err != nil || !strings.Contains(out, "Message (assistant)") || !strings.Contains(out, strings.Repeat("word ", 100)) {
		t.Errorf("msg:final1 = %.100q, %v", out, err)
	}
}

// A ref into Entries a team pruned reads as removed, as a Segment does.
func TestARefIntoPrunedEntriesReadsAsRemoved(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	threeRuns(f)
	mustCompact(t, f.rec, compaction.Compactor{}, compaction.CompactConfig{})
	fresh := f.reload()
	empty := store.NewMemoryStore()
	tool := resultToolOf(fresh, empty, 0)
	got, err := readResult(t, tool, `{"ref":"result:c1"}`)
	if err != nil || !strings.Contains(got, "removed from the Record") {
		t.Errorf("got %q, %v", got, err)
	}
}

// A Segment written before refs has none, and still renders; a digest of it
// names the Segment by its number only.
func TestASegmentWithoutRefsStillRendersAndDigests(t *testing.T) {
	t.Parallel()
	old := core.Segment{Number: 1, Messages: []models.Message{
		{Role: models.RoleUser, Parts: []models.ContentPart{{Kind: models.ContentKindText, Text: "hello"}}},
		{Role: models.RoleAssistant, Parts: []models.ContentPart{{
			Kind: models.ContentKindText, Text: "<tool_calls>\n10:02 a.b {} → ok\n</tool_calls>",
			Metadata: map[string]string{core.MetaTag: core.TagToolCalls},
		}}},
	}}
	digest := compaction.MergeDigest([]core.Segment{old}, nil)
	if !strings.Contains(digest, "Segment 1") || strings.Contains(digest, "Refs:") {
		t.Errorf("digest = %q", digest)
	}
	if got := dump(old.Messages); !strings.Contains(got, "10:02 a.b {} → ok") {
		t.Errorf("dump = %q", got)
	}
}

// A merge digest keeps the refs of what it stands for, and so does the Recap
// writer's input; a merged Segment's refs survive the next merge's digest.
func TestAMergeDigestAndTheMergeAskKeepRefs(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	threeRuns(f)
	mustCompact(t, f.rec, compaction.Compactor{}, compaction.CompactConfig{})
	segment := f.rec.Segments()[0]
	digest := compaction.MergeDigest([]core.Segment{segment}, nil)
	for _, want := range []string{"msg:m01", "msg:m06", "result:c1", "result:c3"} {
		if !strings.Contains(digest, want) {
			t.Errorf("digest lacks %s: %q", want, digest)
		}
	}
	segment.Recap = goodRecap
	ask := compaction.MergeRecapAsk(compaction.MergeRequest{Segments: []core.Segment{segment}})
	if !strings.Contains(ask, "msg:m01") || !strings.Contains(ask, "result:c2") || !strings.Contains(ask, "Keep a ref next to") {
		t.Errorf("ask = %q", ask)
	}
	if strings.Contains(ask, "Update the earlier merged recap") {
		t.Fatal("initial merge asked to update a previous merge")
	}
	// A merged Segment's Recap holds its refs; the cut of its digest line does not drop them.
	merged := core.Segment{Number: 3, Merged: []core.MergedSegment{{Number: 1}, {Number: 2}},
		Recap: "## What happened\n- " + strings.Repeat("x ", 900) + " see result:late1 and msg:late2"}
	ask = compaction.MergeRecapAsk(compaction.MergeRequest{Segments: []core.Segment{merged, segment}})
	if !strings.Contains(ask, "Update the earlier merged recap") || !strings.Contains(ask, "keep each ID with its value") {
		t.Errorf("no guidance for updating an earlier recap: %q", ask)
	}
	if strings.Count(ask, "result:late1") != 1 || strings.Count(ask, "msg:late2") != 1 || !strings.Contains(ask, "result:c2") {
		t.Errorf("the full earlier Recap should carry its own references once: %s", ask)
	}
	if d := compaction.MergeDigest([]core.Segment{merged}, nil); !strings.Contains(d, "result:late1") || !strings.Contains(d, "msg:late2") {
		t.Errorf("merged digest = %q", d)
	}
}

// A Segment is written once: a later compaction leaves an earlier Segment's
// bytes as they were.
func TestALaterCompactionLeavesAnEarlierSegmentsBytes(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	threeRuns(f)
	mustCompact(t, f.rec, compaction.Compactor{}, compaction.CompactConfig{})
	before, _ := json.Marshal(f.rec.Segments()[0])
	f.user("r4", "more", 60)
	f.calls("r4", "", 61, nil, `c9 a.b {}`)
	f.reply("r4", "done", 62)
	f.user("r5", "end", 70)
	f.reply("r5", "bye", 71)
	mustCompact(t, f.rec, compaction.Compactor{}, compaction.CompactConfig{})
	segments := f.rec.Segments()
	if len(segments) < 2 {
		t.Fatalf("segments = %d", len(segments))
	}
	if after, _ := json.Marshal(segments[0]); !bytes.Equal(after, before) {
		t.Errorf("Segment 1 changed:\n%s\n%s", before, after)
	}
}

// A shorter ID can share a prefix with a different visible ID or a ref
// that crosses the digest cut. Neither one makes that shorter ref visible.
func TestDigestKeepsWholeRefsAtTheCut(t *testing.T) {
	t.Parallel()
	for _, prefix := range []string{"result:c10 ", ""} {
		body := prefix + strings.Repeat("界", 1190-len(prefix)) + " result:c12 [result:c1] [result:c12]"
		merged := core.Segment{Number: 3, Merged: []core.MergedSegment{{Number: 1}, {Number: 2}}, Recap: "## What happened\n- " + body}
		digest := compaction.MergeDigest([]core.Segment{merged}, nil)
		if !strings.Contains(digest, "Refs: result:c12 result:c1.") || strings.Contains(digest, "result:c1…") {
			t.Errorf("clipped reference or missing ID: %q", digest)
		}
	}
}

func TestDigestKeepsTheEllipsisOutOfAnID(t *testing.T) {
	t.Parallel()
	body := strings.Repeat("a", 1189) + " result:c12 [result:c1] [result:c12]"
	merged := core.Segment{Number: 3, Merged: []core.MergedSegment{{Number: 1}, {Number: 2}}, Recap: "## What happened\n- " + body}
	digest := compaction.MergeDigest([]core.Segment{merged}, nil)
	if strings.Contains(digest, "result:c12…") || strings.Count(digest, "result:c12") != 1 {
		t.Errorf("digest = %s", digest)
	}
}

func TestDigestHandlesInvalidUTF8InAnEarlierRecap(t *testing.T) {
	t.Parallel()
	merged := core.Segment{Number: 3, Merged: []core.MergedSegment{{Number: 1}, {Number: 2}}, Recap: "## What happened\n- \xff" + strings.Repeat("a", 1200)}
	if digest := compaction.MergeDigest([]core.Segment{merged}, nil); !utf8.ValidString(digest) {
		t.Error("invalid UTF-8 in digest")
	}
}
