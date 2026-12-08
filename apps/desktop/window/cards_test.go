package window

import (
	"image"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// cardBox is where a card stands, its edge included.
func (r *cardRig) cardBox(label string) ui.Rect {
	r.t.Helper()
	return edgeOf(r.t, r.tt, label)
}

// edgeOf is the edge of a card, which is a point around its button.
func edgeOf(t *testing.T, tt *ui.Tester, label string) ui.Rect {
	t.Helper()
	box, ok := tt.Find(label)
	if !ok {
		t.Fatalf("no %s: %q", label, tt.Texts())
	}
	return ui.Rect{X: box.X - 1, Y: box.Y - 1, W: box.W + 2, H: box.H + 2}
}

// putBoth gives every card a place and a size.
func (r *cardRig) putBoth(place, size string) {
	for _, name := range cardNames {
		r.app.setCard(CardPref{Name: name, Place: place, Size: size})
	}
	settle(r.tt)
}

// Small cards stand side by side, two to a row of the sidebar, and a medium
// or large card takes a line of its own, 8 points from the next.
func TestCardsStandTogether(t *testing.T) {
	for _, place := range cardPlaces {
		for _, size := range cardSizes[place] {
			r := newCardRig(t)
			r.putBoth(place, size)
			first, second := r.cardBox("Context card"), r.cardBox("Progress card")
			gap, level := second.Y-(first.Y+first.H), second.X == first.X && second.W == first.W
			if size == cardSmall {
				gap, level = second.X-(first.X+first.W), second.Y == first.Y && second.H == first.H
			}
			if gap != overviewGap || !level {
				t.Errorf("%s, %s: the cards stand at %v and %v", place, size, first, second)
			}
		}
	}
}

// A small card over the composer stands as far from the card over it as from
// the composer under it.
func TestASmallCardStandsEvenly(t *testing.T) {
	r := newCardRig(t)
	r.put(placeComposer, cardSmall)
	over := r.cardBox("Progress card")
	if gap := r.box().Y - (over.Y + over.H); gap != gapLoose {
		t.Errorf("the card stands %v under the progress, want %v", gap, gapLoose)
	}
}

// The progress says how many steps are done when small, the step under way
// from the medium size on, and every step when large. Over the composer the
// small one says the step under way too.
func TestProgressCardSizes(t *testing.T) {
	const now, done = "Run the window tests", "Read chat.go"
	for _, place := range cardPlaces {
		for _, size := range cardSizes[place] {
			r := newCardRig(t)
			r.putBoth(place, size)
			if got, want := r.shows(now), size != cardSmall || place == placeComposer; got != want {
				t.Errorf("%s, %s: the step under way shows: %v, want %v", place, size, got, want)
			}
			if got, want := r.shows(done), size == cardLarge; got != want {
				t.Errorf("%s, %s: every step shows: %v, want %v", place, size, got, want)
			}
			if !r.shows("2 / 3") && !r.shows("/ 3") {
				t.Errorf("%s, %s: the steps done do not show: %q", place, size, r.tt.Texts())
			}
		}
	}
}

// A click anywhere on the card of the progress, its steps among it, opens
// every step, and another click closes them.
func TestProgressCardDetails(t *testing.T) {
	const done = "Read chat.go"
	r := newCardRig(t)
	steps := func() int { return strings.Count(strings.Join(r.tt.Texts(), "\n"), done) }
	before := steps()
	for _, want := range []int{before + 1, before} {
		if err := r.tt.Click("Progress card"); err != nil {
			t.Fatal(err)
		}
		settle(r.tt)
		if got := steps(); got != want {
			t.Errorf("the step shows %d times, want %d: %q", got, want, r.tt.Texts())
		}
	}
}

// A long step is cut in the line of small cards, which keeps to the width of
// the composer and leaves the other card whole.
func TestALongStepGivesWay(t *testing.T) {
	k := newTalk(t)
	k.tt.Resize(snapWidth, snapHeight)
	k.asks("A long task")
	k.worksOn(strings.Repeat("a step with a lot to say ", 20))
	for _, name := range []string{cardContext, cardProgress} {
		k.app.setCard(CardPref{Name: name, Place: placeComposer, Size: cardSmall})
	}
	k.rest()
	context, progress := edgeOf(t, k.tt, "Context card"), edgeOf(t, k.tt, "Progress card")
	whole, room := context.W, k.app.lift.fields[placeComposer].LayoutBounds()
	if progress.X+progress.W != room.X+room.W || progress.H != controlHeight {
		t.Errorf("the progress stands at %v beside %v in %v", progress, context, room)
	}
	k.worksOn("short")
	if context = edgeOf(t, k.tt, "Context card"); context.W != whole {
		t.Errorf("the Context was %v wide beside a long step, and is %v beside a short one", whole, context.W)
	}
}

func TestSnapshotProgressCards(t *testing.T) {
	for _, place := range cardPlaces {
		for _, size := range cardSizes[place] {
			a, _ := pricedApp(t)
			a.overviewShown.Set(true)
			for _, name := range cardNames {
				a.setCard(CardPref{Name: name, Place: place, Size: size})
			}
			snap(t, "cards-"+place+"-"+size, snapWidth+overviewWidth, snapHeight, a.View)
			snapEach(t, "cards-"+place+"-"+size+"-open", image.Pt(snapWidth+overviewWidth, snapHeight), a.View, func(tt *ui.Tester) {
				if err := tt.Click("Progress card"); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}
