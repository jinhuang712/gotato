package window

import (
	"slices"
	"testing"
	"time"
)

// foldsAs writes folds in a few characters: the size of the busy cards, and
// after a slash that of the quiet ones where it is another.
func foldsAs(steps []cardFold) []string {
	out := make([]string, len(steps))
	for i, f := range steps {
		out[i] = f.busy
		if f.quiet != f.busy {
			out[i] += "/" + f.quiet
		}
	}
	return out
}

// The cards step down a size at a time from the size chosen, and the quiet
// ones take each smaller size before the busy ones.
func TestFoldStepsTakeTheQuietCardsDownFirst(t *testing.T) {
	for _, c := range []struct {
		largest string
		want    []string
	}{
		{sizeFull, []string{"full", "full/compact", "compact", "compact/minimal", "minimal"}},
		{sizeCompact, []string{"compact", "compact/minimal", "minimal"}},
		{sizeMinimal, []string{"minimal"}},
		{"", []string{"full", "full/compact", "compact", "compact/minimal", "minimal"}},
	} {
		if got := foldsAs(foldSteps(c.largest)); !slices.Equal(got, c.want) {
			t.Errorf("from %q the steps are %q, want %q", c.largest, got, c.want)
		}
	}
	fold := cardFold{quiet: sizeCompact, busy: sizeFull}
	if fold.size(cardIdle) != sizeCompact || fold.size(cardRunning) != sizeFull || fold.size(cardDone) != sizeFull || fold.size(cardFailed) != sizeFull {
		t.Errorf("only an idle card is quiet: %+v", fold)
	}
}

// heightsOf is a list as tall as these at the steps from Full down.
func heightsOf(tall ...float32) func(int) float32 {
	return func(i int) float32 { return tall[i] }
}

// The cards step down as far as they must at once, stay down for a while
// though there is room again, and then step up only with room to spare.
func TestTheFitStepsDownAtOnceAndUpWithAMargin(t *testing.T) {
	steps := foldSteps(sizeFull)
	now := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	var f foldFit
	if f.settle(steps, heightsOf(300, 280, 260, 240, 220), 400, now); f.fold != steps[0] {
		t.Fatalf("a list that fits is drawn at %+v", f.fold)
	}
	if moved := f.settle(steps, heightsOf(700, 600, 390, 380, 300), 400, now); !moved || f.fold != steps[2] {
		t.Fatalf("a list too tall at two steps is drawn at %+v", f.fold)
	}
	if at, waits := f.growsAgain(now); !waits || !at.Equal(now.Add(fitSettle)) {
		t.Errorf("after a step down the cards may grow at %v, %v", at, waits)
	}
	if f.settle(steps, heightsOf(300, 280, 260, 240, 220), 400, now.Add(fitSettle-time.Second)); f.fold != steps[2] {
		t.Errorf("the cards grew back %v after a step down: %+v", fitSettle-time.Second, f.fold)
	}
	later := now.Add(fitSettle)
	if f.settle(steps, heightsOf(700, 390, 380, 370, 300), 400, later); f.fold != steps[2] {
		t.Errorf("a step that leaves %d points spare was taken: %+v", 10, f.fold)
	}
	if f.settle(steps, heightsOf(700, 384, 380, 370, 300), 400, later); f.fold != steps[1] {
		t.Errorf("a step that leaves %d points spare was not taken: %+v", fitMargin, f.fold)
	}
	if f.settle(steps, heightsOf(300, 280, 260, 240, 220), 400, later); f.fold != steps[0] {
		t.Errorf("the cards did not grow to the largest step that fits: %+v", f.fold)
	}
}

// A larger room than the one the cards stepped down in lets them grow at
// once, and with no room to spare: what they stepped down for is gone.
func TestALargerRoomGrowsTheCardsAtOnce(t *testing.T) {
	steps := foldSteps(sizeFull)
	now := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	var f foldFit
	tall := heightsOf(998, 900, 800, 700, 600)
	f.settle(steps, tall, 700, now)
	if f.fold != steps[3] {
		t.Fatalf("in a room of 700 the cards are drawn at %+v", f.fold)
	}
	if f.settle(steps, tall, 1001, now.Add(time.Second)); f.fold != steps[0] {
		t.Errorf("in a room of 1001 a list of 998 is drawn at %+v", f.fold)
	}
}

// A list that fits at no step is drawn at the smallest, and scrolls. A
// smaller size chosen starts the fit from it.
func TestTheFitEndsAtTheSmallestStep(t *testing.T) {
	now := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	var f foldFit
	f.settle(foldSteps(sizeFull), heightsOf(900, 800, 700, 600, 500), 400, now)
	if f.fold != foldOf(sizeMinimal) {
		t.Errorf("a list too tall at every step is drawn at %+v", f.fold)
	}
	f = foldFit{fold: foldOf(sizeFull)}
	if f.settle(foldSteps(sizeCompact), heightsOf(300, 200, 100), 400, now); f.fold != foldOf(sizeCompact) {
		t.Errorf("after Compact was chosen the cards are drawn at %+v", f.fold)
	}
}

// The pinned cards stay whole while the others fold, and fold only when
// Pinned alone is taller than the sidebar.
func TestPinnedCardsFoldLast(t *testing.T) {
	now := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	var fit tieredFit
	h := fitHeights{pinned: [fitStepsMost]float32{300, 280, 260, 240, 220}, others: [fitStepsMost]float32{500, 300, 250, 200, 80}}
	if !fit.settle(sizeFull, h, 400, now) {
		t.Fatal("nothing changed as the list was first fitted")
	}
	if fit.pinned.fold != foldOf(sizeFull) || fit.others.fold != foldOf(sizeMinimal) {
		t.Errorf("with Pinned of 300 in a room of 400 the folds are %+v and %+v", fit.pinned.fold, fit.others.fold)
	}
	fit = tieredFit{}
	h.pinned = [fitStepsMost]float32{600, 500, 390, 300, 200}
	fit.settle(sizeFull, h, 400, now)
	if fit.pinned.fold != foldOf(sizeCompact) || fit.others.fold != foldOf(sizeMinimal) {
		t.Errorf("with Pinned of 600 in a room of 400 the folds are %+v and %+v", fit.pinned.fold, fit.others.fold)
	}
	if at, waits := fit.growsAgain(now); !waits || !at.Equal(now.Add(fitSettle)) {
		t.Errorf("the cards may grow again at %v, %v", at, waits)
	}
}
