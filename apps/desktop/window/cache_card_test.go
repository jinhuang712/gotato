package window

import (
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
)

// The card warns while the cache ends in 10 minutes or less, and says nothing of
// when it ends while that is not known.
func TestTheCountdownWarnsAndIsLeftOutWhenNotKnown(t *testing.T) {
	c := newQuiet(t)
	c.clock = 55 * time.Minute
	c.moved()
	if !c.app.usage.ends.Peek().Near || !c.says("5m") {
		t.Errorf("the card says %q, near: %v", c.cardTexts("Cache card"), c.app.usage.ends.Peek().Near)
	}
	setCatalogModels(c.app, func(models []contract.ModelInfo) []contract.ModelInfo {
		for i := range models {
			models[i].CacheMinutes = 0
		}
		return models
	})
	settle(c.tt)
	if ends := c.app.usage.ends.Peek(); ends.Known || c.says("5m") {
		t.Errorf("the card says %q while its time is not known: %+v", c.cardTexts("Cache card"), ends)
	}
	c.putCard(cardCache, placeComposer, cardSmall)
	if card := c.cardBox("Cache card"); card.W > 2+2*smallPad+textWidth("Cache", sizeCaption)+gapLoose+textWidth("71%", sizeCaption)+lineSlack {
		t.Errorf("the line is %v wide, with room for a time it does not say", card.W)
	}
}
