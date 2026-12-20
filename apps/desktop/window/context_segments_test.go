package window

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/jinhuang712/gotato/core"
)

func TestContextMergedSegment(t *testing.T) {
	r := newRig(t)
	merge := r.openMergedRecap()
	r.app.ToggleContext()
	settle(r.tt)
	r.clickMessageControl(fmt.Sprintf("Segment #%d", merge.Compaction.Segment))
	if !r.shows(plainText(sampleMergedRecap)) {
		t.Fatalf("missing recap: %q", r.tt.Texts())
	}
	r.clickMessageControl(fmt.Sprintf("Original #%d", merge.Compaction.Merged[0]))
	if !r.shows(plainText(sampleRecap)) {
		t.Fatalf("missing original: %q", r.tt.Texts())
	}
}

func TestContextKeepsExpandedSegment(t *testing.T) {
	a := inspectionSample(t)
	tt := ui.NewTester(a.View, 1320, 778)
	settle(tt)
	if err := tt.Click("Segment #3"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	tt.Resize(670, 880)
	settle(tt)
	if _, ok := tt.Find("Original #1"); !ok {
		t.Fatal("stacking the columns closed the segment")
	}
}
func TestContextWaitsForManualCompaction(t *testing.T) {
	r := newRig(t)
	cv := r.openPriced()
	r.app.ToggleContext()
	settle(r.tt)
	head := func() core.Header { return core.Header{SessionID: "s1", Number: cv.state().Head() + 1} }
	r.feed(core.CompactionStarted{Header: head(), Why: core.CompactionWhyOnDemand})
	if r.shows("Compact now") {
		t.Fatal("another compaction can be started")
	}
	r.clickMessageControl(messagesTitle)
	if !r.shows("when the task finishes") {
		t.Fatal("preview inspected during compaction")
	}
	r.feed(core.CompactionEnded{Header: head()})
	r.until("preview ready after compaction", func() bool { return r.inspections() == 1 })
}
