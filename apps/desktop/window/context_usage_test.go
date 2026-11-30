package window

import (
	"testing"

	"github.com/jinhuang712/gotato/apps/desktop/contract"
	"github.com/jinhuang712/gotato/apps/desktop/timeline"
)

// With no rates the window shows no cost anywhere; with rates it shows the
// cost of each request and of the conversation.
func TestCostOnlyWithRates(t *testing.T) {
	r := newRig(t)
	cv := r.openPriced()
	r.app.overviewShown = true
	r.app.ToggleContext()
	r.tt.Frame()
	if r.shows("$") || r.shows("Cost") {
		t.Fatalf("a cost shows with no rates: %q", r.tt.Texts())
	}
	r.app.catalog.Models = append(r.app.catalog.Models, contract.ModelInfo{ID: pricedModel, Rates: &sonnetRates})
	r.tt.Frame()
	total, ok := r.app.spent(cv.state.Turns())
	if !ok || total <= 0 {
		t.Fatalf("spent = %v %v", total, ok)
	}
	if !r.shows("Cost") || !r.shows(money(total)) {
		t.Errorf("the cost %s does not show: %q", money(total), r.tt.Texts())
	}
	if want := timeline.Cost(timeline.Sum(cv.state.Turns()), sonnetRates); money(want) != money(total) {
		t.Errorf("the sum of the requests %s is not the cost of the sum %s", money(total), money(want))
	}
}
