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

// cardNames are the cards in the order they stand in.
func cardNames() []string {
	var names []string
	for _, kind := range cardDeck() {
		names = append(names, kind.name)
	}
	return names
}

// putBoth gives every card a place and a size.
func (r *cardRig) putBoth(place, size string) {
	for _, name := range cardNames() {
		r.app.cards.setCard(CardPref{Name: name, Place: place, Size: size})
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

// The whole checklist takes the place of the conversation until it shrinks.
func TestProgressCardDetails(t *testing.T) {
	r := newCardRig(t)
	if err := r.tt.Click("Progress card"); err != nil {
		t.Fatal(err)
	}
	settle(r.tt)
	if !r.shows("Read chat.go") || !r.shows("Collapse to card") || r.shows("Progress card") {
		t.Fatalf("expanded checklist: %q", r.tt.Texts())
	}
	if err := r.tt.Click("Collapse to card"); err != nil {
		t.Fatal(err)
	}
	settle(r.tt)
	if !r.shows("Progress card") || r.shows("Collapse to card") {
		t.Fatalf("did not return to Progress: %q", r.tt.Texts())
	}
}

func TestALongStepGivesWay(t *testing.T) {
	k := newTalk(t)
	k.tt.Resize(snapWidth, snapHeight)
	k.asks("A long task")
	k.worksOn(strings.Repeat("a step with a lot to say ", 20))
	for _, name := range []string{cardContext, cardProgress} {
		k.app.cards.setCard(CardPref{Name: name, Place: placeComposer, Size: cardSmall})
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
			a.room.overviewShown.Set(true)
			for _, name := range cardNames() {
				a.cards.setCard(CardPref{Name: name, Place: place, Size: size})
			}
			snapCard(t, a, "cards-"+place+"-"+size, "Progress card")
		}
	}
}

// snapCard starts each theme in the conversation and clicks the header, away
// from any file, log or Stop button. A card can be over the composer too.
func snapCard(t *testing.T, a *App, name, label string) {
	t.Helper()
	at := image.Pt(snapWidth+overviewWidth, snapHeight)
	snap(t, name, at.X, at.Y, a.View)
	snapEach(t, name+"-open", at, func() {
		a.panes.collapseInspection()
		a.View()
	}, func(tt *ui.Tester) {
		settle(tt)
		card := edgeOf(t, tt, label)
		title := ui.Point{X: card.X + cardPadX, Y: card.Y + cardPadY}
		tt.Press(title, 0)
		tt.Release(title)
		settle(tt)
		if _, ok := tt.Find("Collapse to card"); !ok {
			t.Errorf("%s did not expand", label)
		}
	})
}
