package window

import (
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
)

// The tag of the Context says how full it is of what in whole, however long the
// two figures are.
func TestTheContextTagIsNeverCut(t *testing.T) {
	r := newCardRig(t)
	r.put(placeComposer, cardSmall)
	for _, window := range []int{200_000, 400_000, 1_000_000, 1_050_000} {
		setCatalogModels(r.app, func(models []contract.ModelInfo) []contract.ModelInfo {
			for i := range models {
				models[i].WindowTokens = window
			}
			return models
		})
		settle(r.tt)
		figure, of := contextNow{r.app.convs.current().live.Peek().Context(), window}.figure()
		said := figure + " " + of
		card, text := r.box(), r.mustFind(said)
		if wide := textWidth(said, sizeCaption); text.W < wide-1 {
			t.Errorf("%q is %v wide on a card of %v, want %v", said, text.W, card.W, wide)
		}
		if spare := card.X + card.W - text.X - text.W; spare < smallPad || spare > smallPad+lineSlack {
			t.Errorf("%q ends %v before the end of its card, want about %v", said, spare, float32(smallPad))
		}
	}
}
