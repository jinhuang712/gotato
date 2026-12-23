package workload_test

import (
	"bytes"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/internal/reftasks"
	"github.com/jinhuang712/gotato/internal/testkit"
	itext "github.com/jinhuang712/gotato/internal/text"
	"github.com/jinhuang712/gotato/models"
)

// The tests here check that nothing unplanned changes the prefix in the bytes
// the model bridge sends, where the Session compacts and merges. They play the
// long_session task as TestRequestOnlyGrowsAtItsEndAcrossCompactions does, and
// encodes every request with the model bridge for each wire API, with the facts
// of a Claude model, an OpenAI model and a DeepSeek model.

// pairKind says how request next follows request prev at the level of the
// ModelRequest: it extends it, or a compaction closed a Segment between them
// (the Segments before keep their Messages), or a merge did.
type pairKind struct {
	kind string // "extends", "closing" or "merge"
	// before and after are the Messages the two requests open with that belong
	// to a Segment; kept is where in before the Segments left after a merge
	// begin.
	before, after, kept int
}

func classifyPair(t *testing.T, prev, next models.ModelRequest, segments map[string]bool) pairKind {
	t.Helper()
	extends := len(next.Messages) >= len(prev.Messages)
	for i := 0; extends && i < len(prev.Messages); i++ {
		extends = bytes.Equal(jsonOf(t, core.ForModel(prev.Messages[i:i+1])), jsonOf(t, core.ForModel(next.Messages[i:i+1])))
	}
	if extends {
		return pairKind{kind: "extends"}
	}
	before, after := leadingSegments(t, prev, segments), leadingSegments(t, next, segments)
	if startsWith(after, before) {
		return pairKind{kind: "closing", before: len(before), after: len(after)}
	}
	kept := len(before) + 1
	for j := len(before); j >= 1 && len(after) > 0; j-- {
		if startsWith(after[1:], before[j:]) {
			kept = j
		}
	}
	if len(after) == 0 || !strings.Contains(after[0], `segment n=\"1-`) || kept >= len(before) {
		t.Fatalf("the Segments before did not keep their Messages: %d before, %d after", len(before), len(after))
	}
	return pairKind{kind: "merge", before: len(before), after: len(after), kept: kept}
}

// TestWireRequestOnlyGrowsAtItsEndAcrossCompactions checks the prefix in the
// model bridge's bytes where the Session compacts and merges. The long_session
// task is played as in TestRequestOnlyGrowsAtItsEndAcrossCompactions, with and
// without the model's Recap, and the model bridge encodes every request for
// each wire API (Claude, OpenAI and DeepSeek rules). In each pair of
// consecutive requests:
//
//   - the cache key and every option keep their bytes, and the instruction
//     keeps its own, apart from the closing sentence about the tags;
//   - the tool list keeps its bytes, including across the first compaction;
//   - with no compaction between them, the earlier request's elements come first
//     in the later one, byte for byte, cache marks aside;
//   - across a compaction that closed a Segment, the elements of the Segments
//     before come first, byte for byte;
//   - across a merge, the merged Segment comes first, and the elements of the
//     Segments that were left follow it, byte for byte;
//   - on Anthropic, the cache_control marks on the instruction and the tools stay,
//     and each breakpoint of the request lands on the end of the Message it
//     names, and no more than four marks go out.
//
// Gotato places no cache mark at the end of the last Segment (specs/compaction.md), so there is none to check.
func TestWireRequestOnlyGrowsAtItsEndAcrossCompactions(t *testing.T) {
	t.Parallel()
	for _, recap := range []bool{false, true} {
		t.Run(fmt.Sprintf("recap=%t", recap), func(t *testing.T) {
			t.Parallel()
			task := reftasks.LongSession(reftasks.LongSessionConfig{Turns: compactingTurns, PerRun: 10, ResultBytes: 4096, Window: 32_000, Recap: recap})
			store := testkit.MemStore()
			id, sent := playLongAcross(t, store, task, nil)
			segments := segmentTexts(t, store, id)
			var requests []models.ModelRequest
			for _, request := range decodeRequests(t, sent) {
				last := models.TextOf(request.Messages[len(request.Messages)-1])
				if !itext.IsRecapAsk(last) {
					requests = append(requests, request)
				}
			}
			kinds := make([]pairKind, len(requests))
			closings, merges := 0, 0
			for n := 1; n < len(requests); n++ {
				kinds[n] = classifyPair(t, requests[n-1], requests[n], segments)
				switch kinds[n].kind {
				case "closing":
					closings++
				case "merge":
					merges++
				}
			}
			if closings < 10 || merges < 1 {
				t.Fatalf("%d closings and %d merges: the play must compact and merge", closings, merges)
			}
			for _, kind := range wireKinds {
				t.Run(string(kind.api), func(t *testing.T) {
					t.Parallel()
					enc := newWireEncoder(t, kind)
					wires := make([]wireRequest, len(requests))
					for i, request := range requests {
						wires[i] = enc.encode(t, request)
					}
					for n := 1; n < len(requests); n++ {
						wirePair{enc: enc, name: fmt.Sprintf("requests %d and %d", n, n+1), prevReq: requests[n-1], nextReq: requests[n], prev: wires[n-1], next: wires[n], kind: kinds[n]}.check(t)
					}
					t.Logf("%d request pairs, %d across a compaction and %d across a merge", len(requests)-1, closings, merges)
				})
			}
		})
	}
}

// wirePair is two consecutive requests of a Session, as built and as encoded
// for one wire API, and how the second follows the first.
type wirePair struct {
	enc              *wireEncoder
	name             string
	prevReq, nextReq models.ModelRequest
	prev, next       wireRequest
	kind             pairKind
}

// check holds the second request to what the first promised.
func (w wirePair) check(t *testing.T) {
	t.Helper()
	w.checkOptions(t)
	w.checkInstruction(t)
	w.checkTools(t)
	w.checkConversation(t)
	w.checkBreakpoints(t)
}

// checkOptions checks the options and the cache key.
func (w wirePair) checkOptions(t *testing.T) {
	t.Helper()
	pair, prev, next := w.name, w.prev, w.next
	if prev.cacheKey == "" || prev.cacheKey != next.cacheKey {
		t.Errorf("%s: cache key %q, then %q", pair, prev.cacheKey, next.cacheKey)
	}
	for key, value := range prev.body {
		switch key {
		case "messages", "input", "system", "instructions", "tools", "contents", "systemInstruction":
			continue
		}
		if a, b := jsonOf(t, value), jsonOf(t, next.body[key]); !bytes.Equal(a, b) {
			t.Errorf("%s: %q changed\nbefore: %.200s\n after: %.200s", pair, key, a, b)
		}
	}
}

// checkInstruction checks the instruction.
func (w wirePair) checkInstruction(t *testing.T) {
	t.Helper()
	pair, prev, next := w.name, w.prev, w.next
	if prev.instruction != next.instruction {
		t.Errorf("%s: the instruction changed", pair)
	}
	if prev.instructionMarked != next.instructionMarked {
		t.Errorf("%s: the cache mark on the instruction changed", pair)
	}
}

// checkTools checks the tool list.
func (w wirePair) checkTools(t *testing.T) {
	t.Helper()
	pair, prev, next := w.name, w.prev, w.next
	if !slices.Equal(prev.tools, next.tools) {
		t.Errorf("%s: the tool list changed\nbefore: %v\n after: %v", pair, prev.tools, next.tools)
	}
	if len(next.tools) > 0 && w.enc.api == apiAnthropic && len(next.toolMarks) != 1 {
		t.Errorf("%s: %d cache marks on the tools", pair, len(next.toolMarks))
	}
}

// checkConversation checks the conversation.
func (w wirePair) checkConversation(t *testing.T) {
	t.Helper()
	pair, enc, kind := w.name, w.enc, w.kind
	p, n := w.prev.elements, w.next.elements
	switch kind.kind {
	case "extends":
		if len(n) < len(p) || !slices.Equal(p, n[:len(p)]) {
			t.Errorf("%s: the earlier elements do not come first, byte for byte", pair)
		}
	case "closing":
		segment := enc.blocks(t, w.prevReq, kind.before)
		if (segment == 0 && kind.before > 0) || len(n) < segment || !slices.Equal(p[:segment], n[:segment]) {
			t.Errorf("%s: the elements of the Segments before do not come first, byte for byte (%d of them)", pair, segment)
		}
		if enc.blocks(t, w.nextReq, kind.after) <= segment {
			t.Errorf("%s: the new Segment adds no element", pair)
		}
	case "merge":
		merged := enc.blocks(t, w.nextReq, 1)
		from, to := enc.blocks(t, w.prevReq, kind.kept), enc.blocks(t, w.prevReq, kind.before)
		if to <= from || len(n) < merged+to-from || !slices.Equal(p[from:to], n[merged:merged+to-from]) {
			t.Errorf("%s: the elements of the Segments left do not follow the merged Segment, byte for byte (%d of them)", pair, to-from)
		}
	}
}

// checkBreakpoints checks the breakpoints on Anthropic: each lands on the end
// of the Message it names.
func (w wirePair) checkBreakpoints(t *testing.T) {
	t.Helper()
	pair, next := w.name, w.next
	if w.enc.api != apiAnthropic {
		return
	}
	for _, point := range w.nextReq.CacheBreakpoints {
		if point.After != models.CacheAnchorAfterMessage {
			continue
		}
		end := w.enc.blocks(t, w.nextReq, point.Index+1) - 1
		if !slices.Contains(next.marks, end) {
			t.Errorf("%s: the breakpoint after Message %d (element %d) has no cache mark; marks at %v", pair, point.Index, end, next.marks)
		}
	}
	marks := len(next.marks) + len(next.toolMarks)
	if next.instructionMarked {
		marks++
	}
	if marks > 4 {
		t.Errorf("%s: more than four cache marks", pair)
	}
}
