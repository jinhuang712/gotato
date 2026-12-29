package desktop_test

import (
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
)

// The lines the screen test reads, as the toolkit logs a frame a screen
// showed and one no screen showed, with the stamp of a build with the e2e
// tag.
const (
	frameLineShown = "2026/12/08 10:00:00.250000 mygo: frame 412 took 17.3 ms: animation 0.2, layout 1.2 (3 measured, 2 arranged, 1 shaped), " +
		"paint 0.8 (4 painted, 12 reused, 0 moved), present 14.4 (drawn on the GPU: 3 batches (1 clip)), other 0.7; " +
		"2 bindings ran since the frame before; meanwhile the process made 2312 allocations, 171.0 KB, 1 text layouts; GC: 1 cycles ended"
	frameLineHidden = "2026/12/08 10:00:00.258400 mygo: frame 413 took 1.1 ms: animation 0.0, layout 0.3 (1 measured, 1 arranged, 0 shaped), " +
		"paint 0.5 (2 painted, 14 reused, 0 moved), present 0.1 (not shown), other 0.2; " +
		"1 bindings ran since the frame before; meanwhile the process made 40 allocations, 2.0 KB, 0 text layouts; no GC"
)

// A frame's line gives when it ended, what it took, its present, and
// whether a screen showed it; another line of the log is no frame.
func TestFrameOfReadsALineOfTheLog(t *testing.T) {
	shown, ok := frameOf(frameLineShown)
	if !ok || shown.took != 17.3 || shown.present != 14.4 || !shown.shown {
		t.Fatalf("frameOf(shown) = %+v, %v", shown, ok)
	}
	hidden, ok := frameOf(frameLineHidden)
	if !ok || hidden.shown {
		t.Fatalf("frameOf(hidden) = %+v, %v", hidden, ok)
	}
	if got := hidden.at.Sub(shown.at); got != 8400*time.Microsecond {
		t.Errorf("the two frames end %s apart, want 8.4ms", got)
	}
	if _, ok := frameOf("2026/12/08 10:00:00.250000 automation: listening"); ok {
		t.Error("a line that tells no frame was read as one")
	}
}

// A pass tells the time between its frames and their work before the
// present, at the median and at the 95th percentile.
func TestPassOfReadsIntervalsAndWork(t *testing.T) {
	start := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	var frames []screenFrame
	at := start
	for i := range 21 {
		// Every frame ends 8 ms after the one before, but the last, 32 ms.
		step := 8 * time.Millisecond
		if i == 20 {
			step = 32 * time.Millisecond
		}
		at = at.Add(step)
		frames = append(frames, screenFrame{at: at, took: 9, present: 7, shown: true})
	}
	p := passOf(t, "sample", frames)
	if p.frames != 21 || p.interval50 != 8 || p.interval95 != 8 || p.work50 != 2 || p.work95 != 2 {
		t.Errorf("passOf = %+v, want 21 frames, intervals 8 and 8, work 2 and 2", p)
	}
	if got := percentile([]float64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 100}, screenP95); got != 19 {
		t.Errorf("the 95th percentile of twenty samples = %v, want the nineteenth", got)
	}
}

// Two notices make the count reach the old threshold before the next send.
func TestScreenWaitsForTheNumberedReply(t *testing.T) {
	s := contract.SessionInfo{Messages: 2*screenPrompts + 2, Last: &contract.LastRun{
		Status: "completed", Reply: "fake: " + screenText(screenPrompts-1),
	}}
	if screenAnswered(s, screenPrompts) {
		t.Fatal("the previous reply ended the measurement")
	}
	s.Last.Reply = "fake: " + screenReply()
	if !screenAnswered(s, screenPrompts) {
		t.Fatal("the numbered reply did not end the measurement")
	}
}
