package window

import (
	"slices"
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
	if !c.app.usage.ends.Peek().near() || !c.says("5m") {
		t.Errorf("the card says %q, near: %v", c.cardTexts("Cache card"), c.app.usage.ends.Peek().near())
	}
	setCatalogModels(c.app, func(models []contract.ModelInfo) []contract.ModelInfo {
		for i := range models {
			models[i].CacheMinutes = 0
		}
		return models
	})
	settle(c.tt)
	if ends := c.app.usage.ends.Peek(); ends.state != cacheNotKnown || c.says("5m") {
		t.Errorf("the card says %q while its time is not known: %+v", c.cardTexts("Cache card"), ends)
	}
	c.putCard(cardCache, placeComposer, cardSmall)
	if card := c.cardBox("Cache card"); card.W > 2+2*smallPad+cardLineExtra+textWidth("Cache", sizeCaption)+gapLoose+textWidth("71%", sizeCaption)+lineSlack {
		t.Errorf("the line is %v wide, with room for a time it does not say", card.W)
	}
}

// The large card names the last miss while it has a reason, and leaves "Last
// miss" out while the reason is not known, so that it never says a placeholder.
func TestTheLastMissIsLeftOutWhenItsReasonIsNotKnown(t *testing.T) {
	for _, c := range []struct {
		name     string
		switched bool
		reason   string
	}{{"a reason", true, "Model changed"}, {"no reason", false, ""}} {
		turns := slices.Clone(usageTurns)
		for i := range turns {
			turns[i].switched = turns[i].switched && c.switched
		}
		a, _ := usageAppOf(t, usageReads, turns)
		r := rigOf(t, a)
		r.putCard(cardCache, placeSidebar, cardLarge)
		texts := r.cardTexts("Cache card")
		if got := slices.Contains(texts, "Last miss"); got != (c.reason != "") || slices.Contains(texts, c.reason) != (c.reason != "") {
			t.Errorf("%s: the card says %q", c.name, texts)
		}
		for _, placeholder := range []string{"Unknown", "None"} {
			if slices.Contains(texts, placeholder) {
				t.Errorf("%s: the card says %q", c.name, placeholder)
			}
		}
		if !slices.Contains(texts, "Misses") {
			t.Errorf("%s: the card does not say the Turns that missed: %q", c.name, texts)
		}
	}
}
