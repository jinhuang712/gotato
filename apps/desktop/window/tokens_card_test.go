package window

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// The card counts every token that was sent and that came back, also where the
// model has no rates and the card of the cost does not show.
func TestTheTokensAreCountedWithNoRates(t *testing.T) {
	r := usageRig(t)
	setCatalogModels(r.app, func(models []contract.ModelInfo) []contract.ModelInfo {
		for i := range models {
			models[i].Rates = nil
		}
		return models
	})
	settle(r.tt)
	if r.shows("Cost card") {
		t.Fatal("the cost shows while the model has no rates")
	}
	var sent uint64
	for _, turn := range usageTurns {
		sent += turn.read + turn.write + turn.fresh + 200
	}
	r.says("small", "Tokens card", "Tokens", thousands(int(sent)), "Tokens of each request")
	r.putCard(cardTokens, placeSidebar, cardLarge)
	r.says("large", "Tokens card", "Tokens", "126k", "Tokens of each request", "Cache hit", "70%", "88k",
		"Cache write", "27%", "34k", "Not cached", "2%", "2.3k", "Output", "1%", "1.6k", "Requests", "8", "Largest request", "20k")
}

// A provider that says nothing of a cache has its input called input, with no line
// for what it did not say.
func TestTheTokensOfAProviderWithNoCache(t *testing.T) {
	r := blankRig(t)
	if r.shows("Tokens card") {
		t.Error("the tokens show before a request took any")
	}
	r.hears(1, greeting)
	r.hears(2, models.Usage{InputTokens: 3000, OutputTokens: 140})
	r.putCard(cardTokens, placeSidebar, cardLarge)
	r.says("no cache", "Tokens card", "Tokens", "4.2k", "Tokens of each request",
		"Input", "95%", "4k", "Output", "5%", "200", "Requests", "2", "Largest request", "3.1k")
}

// The pointer on a column says what that request took. Past the last one, and with
// the pointer elsewhere on the card, it is the last request.
func TestThePointerOnAColumnSaysItsRequest(t *testing.T) {
	for _, c := range []struct{ card, chart, name string }{
		{cardTokens, "Tokens of each request", tokensTitle}, {cardCost, "Cost of each request", costTitle},
	} {
		r := usageRig(t)
		r.putCard(cardFiles, placeSidebar, cardSmall)
		r.putCard(cardTasks, placeSidebar, cardSmall)
		for size, g := range map[string]squareGrid{cardSmall: lowSkySquares, cardLarge: skySquares} {
			r.putCard(c.card, placeSidebar, size)
			chart := r.mustFind(c.chart)
			for column, want := range map[int]string{0: "Request 1", 4: "Request 5", 7: "Request 8", 12: "Request 8"} {
				r.tt.MoveTo(ui.Point{X: 1, Y: 1})
				r.tt.Advance(time.Second)
				r.tt.MoveTo(ui.Point{X: chart.X + g.span(column+1) - g.side/2, Y: chart.Y + chart.H/2})
				r.tt.Advance(time.Second)
				if !r.shows(want) || !slices.Contains(r.tt.Texts(), c.name) {
					t.Errorf("%s, %s: the pointer on column %d says %q, want %q", c.card, size, column, r.tt.Texts(), want)
				}
			}
		}
	}
}

// A click opens the table of the requests, and the way back is the card.
func TestTheTokensOpenTheRequests(t *testing.T) {
	for _, place := range cardPlaces {
		r := usageRig(t)
		r.putCard(cardTokens, place, cardSmall)
		r.click("Tokens card")
		if !r.shows("Usage") || !r.shows("Request") || r.shows("Tokens card") {
			t.Errorf("%s: a click shows %q", place, r.tt.Texts())
		}
		r.tt.Key(0, ui.KeyEscape)
		settle(r.tt)
		if !r.shows("Tokens card") || r.shows("Collapse to card") {
			t.Errorf("%s: Escape did not return to the card", place)
		}
	}
}
