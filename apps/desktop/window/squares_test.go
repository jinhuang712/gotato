package window

import (
	"slices"
	"testing"
	"time"
)

// amountsOf are parts of the given amounts, in no color.
func amountsOf(amounts ...float64) []squarePart {
	out := make([]squarePart, len(amounts))
	for i, amount := range amounts {
		out[i].amount = amount
	}
	return out
}

// Squares are dealt to the parts by their size and none is left over. A part of a
// whole has one at least, which a part of a column may go without.
func TestSquaresAreDealtByAmount(t *testing.T) {
	for _, c := range []struct {
		name         string
		amounts      []float64
		squares      int
		dealt, whole []int
	}{
		{"the sample cost", []float64{0.332, 0.441, 0.232}, 100, []int{33, 44, 23}, []int{33, 44, 23}},
		{"thirds", []float64{1, 1, 1}, 100, []int{34, 33, 33}, []int{34, 33, 33}},
		{"a part under half a square", []float64{997, 3}, 100, []int{100, 0}, []int{99, 1}},
		{"nothing of one part", []float64{5, 0}, 5, []int{5, 0}, []int{5, 0}},
		{"nothing at all", []float64{0, 0}, 5, []int{0, 0}, []int{0, 0}},
		{"more parts than squares", []float64{5, 1, 1}, 2, []int{2, 0, 0}, []int{1, 1, 0}},
	} {
		parts := amountsOf(c.amounts...)
		if got := dealt(parts, c.squares); !slices.Equal(got, c.dealt) {
			t.Errorf("%s: dealt %v, want %v", c.name, got, c.dealt)
		}
		if got := dealtToAll(parts, c.squares); !slices.Equal(got, c.whole) {
			t.Errorf("%s: dealt to all %v, want %v", c.name, got, c.whole)
		}
	}
}

// A column is as high as its share of the highest one, and a request that took
// anything has a square.
func TestAColumnIsAsHighAsItsShare(t *testing.T) {
	for _, c := range []struct {
		amount, peak float64
		want         int
	}{{70, 70, 7}, {35, 70, 4}, {1, 70, 1}, {0, 70, 0}, {0, 0, 0}} {
		if got := skySquares.height(c.amount, c.peak); got != c.want {
			t.Errorf("%v of %v stands %d squares high, want %d", c.amount, c.peak, got, c.want)
		}
	}
}

// The squares of a card end with the room inside it, in the sidebar and in a small
// card, and a hundred of them stand no higher than the lines beside them.
func TestTheGridsFitTheirCards(t *testing.T) {
	for name, c := range map[string]struct {
		grid squareGrid
		room float32
		want int
	}{
		"strip in the sidebar":   {stripSquares, inside(overviewWidth - 2*overviewPad), 31},
		"skyline in the sidebar": {skySquares, inside(overviewWidth - 2*overviewPad), 31},
		"strip in a small card":  {lowStripSquares, smallRoom, 18},
	} {
		g := c.grid.within(c.room)
		if g.columns != c.want || g.span(g.columns) != c.room {
			t.Errorf("%s: %d columns take %v of %v points, want %d and all of them", name, g.columns, g.span(g.columns), c.room, c.want)
		}
	}
	if tall := hundredSquares.tall(); tall > costGroupCount*kindRow {
		t.Errorf("a hundred squares are %v high beside %d lines", tall, costGroupCount)
	}
	for _, low := range []squareGrid{lowStripSquares, lowSkySquares, planSquares[0]} {
		if low.tall() > cardHead {
			t.Errorf("%+v is %v high under a figure, which leaves %d", low, low.tall(), cardHead)
		}
	}
}

// Every step has a square as long as the smallest fit, and a longer plan fills its
// share of those that do. The squares never leave their room.
func TestAPlanFitsItsRoom(t *testing.T) {
	for _, room := range []struct {
		wide  func(outOf) float32
		grids []squareGrid
		whole int
	}{{inSmall, planSquares, 18}, {planTitleRoom, planLineSquares, 14}, {inTag, []squareGrid{tagSteps}, stepsMost}} {
		for all := 1; all <= 60; all++ {
			for _, n := range []int{0, 1, all / 2, all - 1, all} {
				wide := room.wide(outOf{n, all})
				g, squares := planGrid(outOf{n, all}, wide, room.grids)
				if g.span(g.columns) > wide || g.columns != squares.all {
					t.Fatalf("%d steps take %v of %v points in %d squares of %d", all, g.span(g.columns), wide, squares.all, g.columns)
				}
				if whole := squares.all == all; whole != (all <= room.whole) {
					t.Errorf("%d steps in %v points have %d squares, want one each up to %d", all, wide, squares.all, room.whole)
				}
				if (squares.n == 0) != (n == 0) || (squares.n == squares.all) != (n == all) {
					t.Errorf("%d of %d steps fill %+v", n, all, squares)
				}
			}
		}
	}
}

// The times beside the title of a small card are short enough to stand there,
// whatever they are.
func TestBriefTimesFitBesideATitle(t *testing.T) {
	room := func(title string) float32 {
		return smallRoom - cardIconSlot - textWidth(title, sizeCaption) - endsSmall - endsGap
	}
	for d, want := range map[time.Duration]string{
		0: "", 20 * time.Millisecond: "0.1s", 600 * time.Millisecond: "0.6s", 1240 * time.Millisecond: "1.2s",
		9960 * time.Millisecond: "10s", 72 * time.Second: "72s", 125 * time.Second: "125s",
	} {
		got := briefLatency(d)
		if got != want {
			t.Errorf("%v reads %q, want %q", d, got, want)
		}
		if wide := textWidth(got, sizeCaption); wide > room(speedTitle) {
			t.Errorf("%q is %v wide beside %s, which leaves %v", got, wide, speedTitle, room(speedTitle))
		}
	}
	for minutes, want := range map[int]string{1: "<1m", 42: "42m", 60: "1h", 65: "1h", 1439: "23h"} {
		got := cacheEnd{state: cacheLasts, minutes: minutes}.brief()
		if got != want {
			t.Errorf("%d minutes read %q, want %q", minutes, got, want)
		}
		if wide := textWidth(got, sizeCaption); wide > room(cacheTitle) {
			t.Errorf("%q is %v wide beside %s, which leaves %v", got, wide, cacheTitle, room(cacheTitle))
		}
	}
}
