package window

import (
	"errors"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/jinhuang712/gotato/harness/contract"
)

// someHelpers are two sub-agents on two models.
func someHelpers() []contract.Helper {
	return []contract.Helper{
		{Usage: []contract.ModelUsage{{Model: "a", Requests: 3, InputTokens: 20_000, OutputTokens: 1_000, Cost: 0.11, Priced: true}}},
		{Usage: []contract.ModelUsage{{Model: "b", Requests: 1, InputTokens: 7_000, OutputTokens: 400, Cost: 0.032, Priced: true}}},
	}
}

func TestHelperCostOf(t *testing.T) {
	if got := helperCostOf(someHelpers()); got.count != 2 || got.tokens != 28_400 || money(got.cost) != "$0.142" || got.unpriced {
		t.Errorf("two sub-agents = %+v", got)
	}
	helpers := someHelpers()
	helpers[1].Usage[0].Cost, helpers[1].Usage[0].Priced = 0, false
	if got := helperCostOf(helpers); !got.unpriced || got.tokens != 28_400 {
		t.Errorf("one of them on a model with no rates = %+v", got)
	}
	if got := helperCostOf(nil); got != (helperCost{}) {
		t.Errorf("none = %+v", got)
	}
}

// The line of the sub-agents stands beside the total and is no part of it. A
// conversation with none has no line, and a reading that fails keeps the last.
func TestTheCostOfTheSubAgents(t *testing.T) {
	r := newRig(t)
	cv := r.openPriced()
	r.app.panes.showInspection(inspectionTarget{card: cardCost})
	settle(r.tt)
	const whole = "101,800"
	if r.shows("Sub-agents") || !r.shows(whole) {
		t.Fatalf("without sub-agents the view shows %q", r.tt.Texts())
	}
	r.tt.Key(0, ui.KeyEscape)
	settle(r.tt)
	set := func(helpers []contract.Helper, err error) {
		r.daemon.mu.Lock()
		defer r.daemon.mu.Unlock()
		r.daemon.helpers, r.daemon.helpersErr = helpers, err
	}
	set(someHelpers(), nil)
	r.app.panes.showInspection(inspectionTarget{card: cardCost})
	settle(r.tt)
	r.untilShows("Sub-agents")
	for _, want := range []string{"Not in the total", "28,400 tokens", "$0.142", whole} {
		if !r.shows(want) {
			t.Errorf("missing %q in %q", want, r.tt.Texts())
		}
	}
	set(nil, errors.New("gone"))
	cv.live.Notify()
	settle(r.tt)
	if !r.shows("$0.142") {
		t.Error("a reading that failed took the line away")
	}
}

func TestSnapshotCostHelpers(t *testing.T) {
	a, cv := costViewApp(t, costRecord)
	helpersOf(a.daemon, cv).hear(helperCostOf(someHelpers()))
	a.panes.showInspection(inspectionTarget{card: cardCost})
	snap(t, "cost-helpers", costTestWidth, costTestHeight, a.View)
}
