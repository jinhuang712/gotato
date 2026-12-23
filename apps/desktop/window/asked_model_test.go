package window

import (
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"

	"github.com/jinhuang712/gotato/harness/contract"
)

// A provider answers under a name of its own: with a date, or one that another
// provider sells under its own price. A request costs what the model costs that
// it was sent to, whatever answered.
func TestARequestIsPricedAsTheModelItWasSentTo(t *testing.T) {
	used := models.Usage{InputTokens: 1_000_000}
	for name, c := range map[string]struct {
		asked, answered string
		want            float64
	}{
		"a date after the name of a small model": {"p/five-mini", "five-mini-2026-03-17", 1},
		"a name that two providers sell":         {"q/five-mini", "five-mini", 2},
		"the name of another model":              {"q/five-mini", "five", 2},
	} {
		events := cacheEvents([]models.Usage{used})
		for i, e := range events {
			if e, ok := e.(core.ReplyEnded); ok {
				e.Model = c.answered
				events[i] = e
			}
		}
		created := core.SessionCreated{Header: core.NewHeader("s1", "", 0), Metadata: map[string]string{contract.SessionAgent: contract.ProfileName(c.asked, "high")}}
		a, cv := usageAppWith(t, append([]core.Event{created}, events...))
		a.catalog.hear(contract.Catalog{Models: []contract.ModelInfo{
			{ID: "p/five", Rates: &contract.Rates{Input: 10}}, {ID: "p/five-mini", Rates: &contract.Rates{Input: 1}}, {ID: "q/five-mini", Rates: &contract.Rates{Input: 2}},
		}})
		if got, ok := a.usage.spent(cv.state().Requests()); !ok || !sameCost(got, c.want) {
			t.Errorf("%s: a million tokens cost %v, known %v, want %v", name, got, ok, c.want)
		}
	}
}
