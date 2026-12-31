package window

import "testing"

// The shares and the costs of the large card stand in columns whose right edges
// are in line. Over the composer the sources stand beside the kinds, and the two
// start level.
func TestTheFiguresOfTheCostStandInColumns(t *testing.T) {
	r := usageRig(t)
	kinds, sources := costRows(r.app.usage.costFigures.Peek())
	value := func(i int, ofKinds bool) string {
		if ofKinds {
			return kinds[i].value
		}
		return sources[i].value
	}
	edge := func(text string) float32 {
		box := r.mustFind(text)
		return box.X + box.W
	}
	r.putCard(cardCost, placeSidebar, cardLarge)
	want := edge(value(0, true))
	for i := range kinds {
		if got := edge(value(i, true)); got != want {
			t.Errorf("the cost of kind %d ends at %v, want %v", i, got, want)
		}
	}
	for i := range sources {
		if got := edge(value(i, false)); got != want {
			t.Errorf("the cost of source %d ends at %v, want %v", i, got, want)
		}
	}
	r.putCard(cardCost, placeComposer, cardLarge)
	for i := range 3 {
		kind, source := r.mustFind(value(i, true)), r.mustFind(value(i, false))
		if kind.Y != source.Y || kind.X >= source.X {
			t.Errorf("kind %d stands at %v and source %d at %v, want one line", i, kind, i, source)
		}
		if a, b := edge(value(i, true)), edge(value(0, true)); a != b {
			t.Errorf("the costs of kinds %d and 0 end at %v and %v, in one column", i, a, b)
		}
		if a, b := edge(value(i, false)), edge(value(0, false)); a != b {
			t.Errorf("the costs of sources %d and 0 end at %v and %v, in one column", i, a, b)
		}
	}
}

// The large card lists every source that cost something, in the sidebar and
// over the composer, and its body is as high as its lines.
func TestTheCostCardHoldsEverySource(t *testing.T) {
	r := usageRig(t)
	_, sources := costRows(r.app.usage.costFigures.Peek())
	if len(sources) < 3 {
		t.Fatalf("the sample has %d sources", len(sources))
	}
	for _, place := range cardPlaces {
		r.putCard(cardCost, place, cardLarge)
		for _, source := range sources {
			if !r.shows(source.name) {
				t.Errorf("%s: the source %q does not show: %q", place, source.name, r.tt.Texts())
			}
		}
	}
	large := CardPref{Name: cardCost, Place: placeSidebar, Size: cardLarge}
	tall := curveOver + skySquares.tall() + curveOver + 3*tableTall + tableOver + float32(len(sources))*tableTall
	if got := r.app.cards.costBody(large, overviewWidth-2*overviewPad); got != tall {
		t.Errorf("the body of the large card in the sidebar is %v high", got)
	}
}
