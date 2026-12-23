package window

import "testing"

// The shares and the costs of the large card stand in columns whose right edges
// are in line, over the composer in each of the three columns as in the one of
// the sidebar.
func TestTheFiguresOfTheCostStandInColumns(t *testing.T) {
	r := usageRig(t)
	sum := r.app.usage.cost.Peek()
	value := func(i int, kinds bool) string {
		if kinds {
			return money(sum.Kinds[i].Cost)
		}
		return money(sum.Sources[i].Cost)
	}
	edge := func(text string) float32 {
		box := r.mustFind(text)
		return box.X + box.W
	}
	r.putCard(cardCost, placeSidebar, cardLarge)
	want := edge(value(0, true))
	for i := range sum.Kinds {
		if got := edge(value(i, true)); got != want {
			t.Errorf("the cost of kind %d ends at %v, want %v", i, got, want)
		}
	}
	for i := range sum.Sources {
		if got := edge(value(i, false)); got != want {
			t.Errorf("the cost of source %d ends at %v, want %v", i, got, want)
		}
	}
	r.putCard(cardCost, placeComposer, cardLarge)
	// The first source stands under the first kind, and the second under the
	// second.
	for i := range 3 {
		if a, b := edge(value(i, true)), edge(value(i, false)); a != b {
			t.Errorf("the costs of kind %d and source %d end at %v and %v, in one column", i, i, a, b)
		}
	}
	first, second := r.mustFind(value(0, true)), r.mustFind(value(1, true))
	if first.Y != second.Y || second.X <= first.X {
		t.Errorf("the kinds stand at %v and %v, want one line", first, second)
	}
}

// The large card lists every source that cost something, in the sidebar and
// over the composer, and its body is as high as its lines.
func TestTheCostCardHoldsEverySource(t *testing.T) {
	r := usageRig(t)
	sum := r.app.usage.cost.Peek()
	if len(sum.Sources) < 3 {
		t.Fatalf("the sample has %d sources", len(sum.Sources))
	}
	for _, place := range cardPlaces {
		r.putCard(cardCost, place, cardLarge)
		for _, source := range sum.Sources {
			if !r.shows(source.Name) {
				t.Errorf("%s: the source %q does not show: %q", place, source.Name, r.tt.Texts())
			}
		}
	}
	large := CardPref{Name: cardCost, Place: placeSidebar, Size: cardLarge}
	tall := cardBarOver + cardBar + 8 + 3*tableTall + 8 + float32(len(sum.Sources))*tableTall
	if got := r.app.cards.costBody(large, overviewWidth-2*overviewPad); got != tall {
		t.Errorf("the body of the large card in the sidebar is %v high", got)
	}
}
