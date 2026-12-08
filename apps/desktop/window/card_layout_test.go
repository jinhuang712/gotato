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

// A card the person never touched stands at its place among the others.
func TestLayoutHoldsEveryCard(t *testing.T) {
	moved := CardPref{Name: cardProgress, Place: placeSidebar, Size: cardSmall}
	want := []CardPref{{Name: cardContext, Place: placeSidebar, Size: cardLarge}, moved}
	if got := (Prefs{Cards: []CardPref{moved}}).layout(); !reflect.DeepEqual(got, want) {
		t.Errorf("the layout is %v, want %v", got, want)
	}
}
