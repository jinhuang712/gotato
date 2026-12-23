package window

import (
	"testing"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"

	"github.com/jinhuang712/gotato/harness/timeline"
)

// A card has room for one step and always names one. The page stands on the
// step under way or the blocked one, and on none while the plan waits.
func TestTheStepThatStandsForAPlan(t *testing.T) {
	running := timeline.Run{Running: true}
	states := map[rune]contract.StepState{'d': contract.StepDone, 'i': contract.StepInProgress, 'b': contract.StepBlocked, 'p': contract.StepPending}
	for marks, want := range map[string]struct {
		run     timeline.Run
		state   planState
		card    string
		heading string
	}{
		"dip": {running, planRunning, "2", "2"},
		"dpb": {running, planBlocked, "2", "3"},
		"dpp": {running, planPending, "2", ""},
		"ddd": {running, planDone, "3", "All steps complete"},
		"ddi": {timeline.Run{Status: core.RunStatusCanceled}, planStopped, "3", "3"},
	} {
		var steps []contract.Step
		for i, mark := range marks {
			steps = append(steps, contract.Step{Label: string(rune('1' + i)), State: states[mark]})
		}
		p := planOf(timeline.Semantic{Steps: steps}, want.run)
		if p.state != want.state || p.inCard().Label != want.card || p.heading() != want.heading {
			t.Errorf("%s: state %d, the card names %q and the page %q, want %+v", marks, p.state, p.inCard().Label, p.heading(), want)
		}
	}
}
