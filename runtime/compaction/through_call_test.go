package compaction_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/internal/text"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/compaction"
)

// shownCall is a call of a read tool as a text shows it to the model: the
// arguments of call.
type shownCall struct {
	Name       string          `json:"name"`
	Parameters json.RawMessage `json:"parameters"`
}

// shownCalls are the calls that in shows, in order.
func shownCalls(t *testing.T, in string) []shownCall {
	t.Helper()
	var out []shownCall
	for _, rest := range strings.Split(in, models.CallToolName+" {")[1:] {
		var call shownCall
		if err := json.NewDecoder(strings.NewReader("{" + rest)).Decode(&call); err != nil {
			t.Fatalf("a shown call is not JSON: %v, in %q", err, in)
		}
		out = append(out, call)
	}
	return out
}

// runShown makes a shown call against the fixture's Record, with pages of page
// bytes, and returns what the model reads.
func (f *fixture) runShown(call shownCall, page int) string {
	f.t.Helper()
	readBack := readBackOf(f.rec, f.store, page)
	readBack.ThroughCall = true
	tools, err := readBack.Tools(f.ctx)
	if err != nil {
		f.t.Fatal(err)
	}
	for _, tool := range tools {
		if tool.Spec().ID != call.Name {
			continue
		}
		out, err := readResult(f.t, tool, string(call.Parameters))
		if err != nil {
			f.t.Fatalf("%s %s: %v", call.Name, call.Parameters, err)
		}
		return out
	}
	f.t.Fatalf("a text shows a call of %q", call.Name)
	return ""
}

// With the read tools behind call, the header of a Segment shows three calls the
// model can make as they are written, and each reads the originals. The rest of
// the Segment is the one of declared tools.
func TestASegmentShowsTheCallsOfReadToolsBehindCall(t *testing.T) {
	t.Parallel()
	f, declared := newFixture(t), newFixture(t)
	threeRuns(f)
	threeRuns(declared)
	mustCompact(t, f.rec, compaction.Compactor{ThroughCall: true}, compaction.CompactConfig{})
	mustCompact(t, declared.rec, compaction.Compactor{}, compaction.CompactConfig{})

	header := f.rec.Segments()[0].Messages[0].Parts[0].Text
	want := `<segment n="1" from="2026-10-19T10:01:00Z" to="2026-10-19T10:41:00Z">
Segment 1. The messages are word for word; reasoning,
intermediate steps, tool calls and their results were left out. read_result returns what a ref
stands for: call {"name":"read_result","parameters":{"ref":"calls:1.1"}}
lists tool calls, each with the ref of its result.
call {"name":"read_segment","parameters":{"segment":1}} returns the segment in full;
call {"name":"read_segment","parameters":{"find":"text"}} searches all segments.
</segment>`
	if header != want {
		t.Fatalf("header =\n%s\nwant\n%s", header, want)
	}
	shown := shownCalls(t, header)
	for i, holds := range []string{`payments.get_batch {"batch_id":"B-1"} → ok [result:c1]`, "TOOLRESULT-c1", "Search for \"text\""} {
		if out := f.runShown(shown[i], 0); !strings.Contains(out, holds) {
			t.Errorf("%s %s = %q, want %q in it", shown[i].Name, shown[i].Parameters, out, holds)
		}
	}
	_, rest, _ := strings.Cut(dump(f.rec.Segments()[0].Messages), "</segment>")
	_, restDeclared, _ := strings.Cut(dump(declared.rec.Segments()[0].Messages), "</segment>")
	if rest != restDeclared {
		t.Errorf("the Segment after its header =\n%s\nwant\n%s", rest, restDeclared)
	}
}

// A folded Message shows the call that returns it whole.
func TestAFoldedMessageShowsTheCallThatReadsItWhole(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	long := strings.Repeat("word ", 5000)
	f.user("r1", long+"THE-END", 1)
	f.reply("r1", "done", 2)
	f.user("r2", "next", 3)
	f.reply("r2", "ok", 4)
	mustCompact(t, f.rec, compaction.Compactor{ThroughCall: true}, compaction.CompactConfig{})
	segment := dump(f.rec.Segments()[0].Messages)
	_, fold, _ := strings.Cut(segment, "of this message are folded here. ")
	if !strings.HasPrefix(fold, `call {"name":"read_result","parameters":{"ref":"msg:m01"}} returns it whole.`) {
		t.Fatalf("the fold says %.200q", fold)
	}
	if out := f.runShown(shownCalls(t, fold)[0], 0); !strings.Contains(out, long+"THE-END") {
		t.Errorf("the shown call returned %d bytes, want the message whole", len(out))
	}
}

// The header of a merged Segment shows calls that read the originals of the
// Segments it stands for, and nothing in it names a tool the model cannot call
// by its name.
func TestAMergedSegmentShowsTheCallsOfReadToolsBehindCall(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	threeRuns(f)
	closing := func() {
		compactor := withRecap()
		compactor.ThroughCall = true
		mustCompact(t, f.rec, compactor, compaction.CompactConfig{}, compaction.WithRecapContext(f.contextOf(nil)))
	}
	closing()
	f.user("r4", "one more question", 60)
	f.reply("r4", strings.Repeat("an answer ", 300), 61)
	closing()
	result, err := compaction.MergeOldest(f.ctx, f.rec, compaction.Compactor{ThroughCall: true}, 700, compaction.MergeAsk{})
	if err != nil || !result.Merged {
		t.Fatalf("merge = %+v, %v", result, err)
	}
	messages := f.rec.Segments()[0].Messages
	header := messages[0].Parts[0].Text
	if want := `Merged segments. call {"name":"read_segment","parameters":{"segment":1}} returns one of them in full, for each segment in 1-2. ` +
		`call {"name":"read_segment","parameters":{"find":"text"}} searches them. call {"name":"read_result","parameters":{"ref":"calls:1.1"}} opens a reference.`; !strings.Contains(header, want) {
		t.Fatalf("header =\n%s\nwant in it\n%s", header, want)
	}
	shown := shownCalls(t, header)
	for i, holds := range []string{"TOOLRESULT-c1", "Search for \"text\"", "[result:c1]"} {
		if out := f.runShown(shown[i], 0); !strings.Contains(out, holds) {
			t.Errorf("%s %s = %q, want %q in it", shown[i].Name, shown[i].Parameters, out, holds)
		}
	}
	for _, direct := range []string{"read_result(", "read_segment("} {
		if whole := dump(messages); strings.Contains(whole, direct) {
			t.Errorf("the merged Segment names %q:\n%s", direct, whole)
		}
	}
}

// Every page shows the call of the next, for a ref, a Segment and a search, and
// following them reads all of it. The words a model searched for stay whole in
// the shown call, quotes and tags too, once the result is escaped for a request.
func TestEveryPageShowsTheCallOfTheNext(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	var orders strings.Builder
	for i := range 40 {
		fmt.Fprintf(&orders, "\"order\" <segment %03d> is paid & shipped\n", i)
	}
	f.user("r1", orders.String(), 1)
	f.reply("r1", "done", 2)
	f.user("r2", "next", 3)
	f.reply("r2", "ok", 4)
	mustCompact(t, f.rec, compaction.Compactor{ThroughCall: true}, compaction.CompactConfig{})
	for name, c := range map[string]struct {
		first shownCall
		last  string
	}{
		"ref":     {shownCall{"read_result", json.RawMessage(`{"ref":"msg:m01"}`)}, "039> is paid"},
		"segment": {shownCall{"read_segment", json.RawMessage(`{"segment":1}`)}, "039> is paid"},
		"search":  {shownCall{"read_segment", json.RawMessage(`{"find":"\"ORDER\" <segment 0","segment":1}`)}, "more lines in msg:m01"},
	} {
		seen, turned := "", 0
		for call := c.first; turned < 100; turned++ {
			out := f.runShown(call, 256)
			seen += out
			at := strings.LastIndex(out, "\nMore: ")
			if at < 0 {
				break
			}
			more := out[at:]
			shown := shownCalls(t, more)
			if len(shown) != 1 || !strings.HasSuffix(more, "}.") || text.EscapeTags(more) != more {
				t.Fatalf("%s: the page ends %q", name, more)
			}
			call = shown[0]
		}
		if turned == 0 || turned == 100 || !strings.Contains(seen, c.last) || !strings.Contains(seen, "\nEnd of ") {
			t.Errorf("%s: %d pages turned, without %q or the end:\n%s", name, turned, c.last, seen)
		}
	}
}

// A search of a declared read_segment names its next page as it always did.
func TestASearchPageOfADeclaredToolNamesTheNextDirectly(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.user("r1", strings.Repeat("the order is paid and shipped to the customer\n", 9), 1)
	f.reply("r1", "done", 2)
	f.user("r2", "next", 3)
	f.reply("r2", "ok", 4)
	mustCompact(t, f.rec, compaction.Compactor{}, compaction.CompactConfig{})
	for arguments, want := range map[string]string{
		`{"find":"order"}`:             "\nMore: read_segment(find=\"order\", page=2).",
		`{"find":"order","segment":1}`: "\nMore: read_segment(find=\"order\", segment=1, page=2).",
	} {
		if out, err := readResult(t, segmentToolOf(f.rec, f.store, 256), arguments); err != nil || !strings.HasSuffix(out, want) {
			t.Errorf("%s = %q, %v, want it to end %q", arguments, out, err, want)
		}
	}
}
