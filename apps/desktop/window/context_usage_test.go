package window

import (
	"testing"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// With no rates the window shows no cost anywhere; with rates it shows the
// cost of each request and of the conversation.
func TestCostOnlyWithRates(t *testing.T) {
	r := newRig(t)
	cv := r.openPriced()
	r.app.overviewShown.Set(true)
	r.app.openInspection(inspectionTarget{card: usageTarget})
	r.tt.Frame()
	if r.shows("$") || r.shows("Cost") {
		t.Fatalf("a cost shows with no rates: %q", r.tt.Texts())
	}
	setCatalogModels(r.app, func(models []contract.ModelInfo) []contract.ModelInfo {
		return append(models, contract.ModelInfo{ID: pricedModel, Rates: &sonnetRates})
	})
	r.tt.Frame()
	total, ok := r.app.spent(cv.live.Peek().Turns())
	if !ok || total <= 0 {
		t.Fatalf("spent = %v %v", total, ok)
	}
	if !r.shows("Cost") || !r.shows(money(total)) {
		t.Errorf("the cost %s does not show: %q", money(total), r.tt.Texts())
	}
	if want := timeline.Cost(timeline.Sum(cv.live.Peek().Turns()), sonnetRates); money(want) != money(total) {
		t.Errorf("the sum of the requests %s is not the cost of the sum %s", money(total), money(want))
	}
}

// The first token of a request is written even under one second, which is
// how long it takes when the prompt is read from the cache.
func TestFirstTokenShowsUnderASecond(t *testing.T) {
	for _, c := range []struct {
		d    time.Duration
		want string
	}{
		{0, ""},
		{999 * time.Microsecond, ""},
		{time.Millisecond, "1 ms"},
		{340 * time.Millisecond, "340 ms"},
		{1640 * time.Millisecond, "1.6s"},
		{75 * time.Second, "1m 15s"},
	} {
		if got := firstToken(c.d); got != c.want {
			t.Errorf("firstToken(%v) = %q, want %q", c.d, got, c.want)
		}
	}
	r := newRig(t)
	cv := r.openPriced()
	r.app.openInspection(inspectionTarget{card: usageTarget})
	r.tt.Frame()
	for _, turn := range cv.live.Peek().Turns() {
		if turn.FirstToken <= 0 || !r.shows(firstToken(turn.FirstToken)) {
			t.Errorf("request %d: first token %v does not show: %q", turn.Number, turn.FirstToken, r.tt.Texts())
		}
	}
}
