package window

import (
	"reflect"
	"testing"

	"github.com/egoist/mygo/ui"
)

// Cards stand side by side as far as they fit, and a line is as high as the
// highest card in it.
func TestSpotsOf(t *testing.T) {
	const room = 100
	sizes := []ui.Size{{Width: 40, Height: 20}, {Width: 40, Height: 30}, {Width: room, Height: 10}, {Width: 40, Height: 20}}
	want := []ui.Rect{
		{W: 40, H: 20},
		{X: 40 + overviewGap, W: 40, H: 30},
		{Y: 30 + overviewGap, W: room, H: 10},
		{Y: 40 + 2*overviewGap, W: 40, H: 20},
	}
	var got []ui.Rect
	for _, spot := range spotsOf(make([]CardPref, len(sizes)), sizes, room) {
		got = append(got, spot.box)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the cards stand at %v, want %v", got, want)
	}
}

// The progress gives way in the line of small cards as far as it can be read,
// and where that does not make the line fit, it keeps its width, up to the
// room's, as the cards take another line.
func TestFitLine(t *testing.T) {
	const other = 100
	cards := []CardPref{{cardContext, placeComposer, cardSmall}, {cardProgress, placeComposer, cardSmall}}
	for _, c := range []struct{ step, room, want float32 }{
		{200, 400, 200},
		{300, 400, 400 - other - overviewGap},
		{300, 250, 300 - (other + overviewGap + 300 - 250)},
		{300, 200, 200},
		{180, 200, 180},
		{50, 120, 50},
	} {
		sizes := []ui.Size{{Width: other}, {Width: c.step}}
		fitLine(cards, sizes, c.room)
		if sizes[1].Width != c.want {
			t.Errorf("a step %v wide in %v is %v wide, want %v", c.step, c.room, sizes[1].Width, c.want)
		}
	}
}

// A card the person never touched stands at its place among the others.
func TestLayoutHoldsEveryCard(t *testing.T) {
	moved := CardPref{Name: cardProgress, Place: placeSidebar, Size: cardSmall}
	want := []CardPref{
		{Name: cardContext, Place: placeSidebar, Size: cardLarge}, moved,
		{Name: cardFiles, Place: placeSidebar, Size: cardLarge}, {Name: cardTasks, Place: placeSidebar, Size: cardLarge},
		{Name: cardCost, Place: placeSidebar, Size: cardSmall}, {Name: cardCache, Place: placeSidebar, Size: cardSmall}, {Name: cardSpeed, Place: placeSidebar, Size: cardSmall},
		{Name: cardTokens, Place: placeSidebar, Size: cardSmall},
		{Name: cardExtensions, Place: placeSidebar, Size: cardSmall}, {Name: cardSources, Place: placeSidebar, Size: cardSmall}, {Name: cardMCP, Place: placeSidebar, Size: cardMedium},
	}
	if got := (Prefs{Cards: []CardPref{moved}}).layout(); !reflect.DeepEqual(got, want) {
		t.Errorf("the layout is %v, want %v", got, want)
	}
}
