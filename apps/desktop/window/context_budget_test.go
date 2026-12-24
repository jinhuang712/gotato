package window

import (
	"errors"
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"
)

// budgets answers every inspection with a segment budget.
func (r *rig) budgets(tokens int, err error) {
	r.daemon.mu.Lock()
	defer r.daemon.mu.Unlock()
	r.daemon.contextReport, r.daemon.contextErr = record.Report{SegmentBudgetTokens: tokens}, err
}

// The segments stand beside the budget in force. It is read when the page
// opens, after a compaction and once a Run settles, and not for each Event.
func TestTheSegmentBudgetIsReadWhenItCanChange(t *testing.T) {
	r := newRig(t)
	cv := r.openPriced()
	header := func() core.Header {
		return core.Header{SessionID: "s1", RunID: "run-2", Number: cv.live.Peek().Head() + 1}
	}
	r.budgets(9000, nil)
	r.app.ToggleContext()
	settle(r.tt)
	if n := r.inspections(); n != 0 {
		t.Fatalf("%d inspections for a conversation with no segment", n)
	}

	closed := func(number, tokens int) {
		r.feed(core.SegmentClosed{Header: header(), Segment: core.Segment{Number: number, Recap: "Earlier work"}})
		r.feed(core.CompactionEnded{Header: header(), Compaction: &core.Compaction{Segment: number}, Segments: []int{number}})
		r.feed(core.ContextBuilt{Header: header(), Parts: []core.ContextPart{{Kind: core.ContextPartKindSegment, Name: "1", Tokens: tokens}}})
		// The provider counts it as estimated.
		r.feed(core.TurnEnded{Header: header(), Usage: models.Usage{InputTokens: uint64(tokens)}})
	}
	r.feed(core.RunStarted{Header: header()})
	closed(1, 3000)
	r.until("the budget", func() bool { return r.shows("3k / 9k") })
	read := r.inspections()
	for range 5 {
		r.feed(core.ContextBuilt{Header: header(), Parts: []core.ContextPart{{Kind: core.ContextPartKindSegment, Name: "1", Tokens: 3000}}})
	}
	if n := r.inspections(); n != read {
		t.Errorf("%d inspections during a Run's requests, want none", n-read)
	}

	r.budgets(4000, nil)
	r.feed(core.RunEnded{Header: header(), Status: core.RunStatusCompleted})
	r.until("the budget after the Run", func() bool { return r.shows("3k / 4k") })

	// A reading that fails leaves the last one known.
	r.budgets(0, errors.New("the Daemon is gone"))
	read = r.inspections()
	r.feed(core.RunStarted{Header: header()})
	r.feed(core.RunEnded{Header: header(), Status: core.RunStatusCompleted})
	r.until("another reading", func() bool { return r.inspections() > read })
	settle(r.tt)
	if !r.shows("3k / 4k") {
		t.Errorf("a failed reading took the budget away: %q", r.tt.Texts())
	}
}
