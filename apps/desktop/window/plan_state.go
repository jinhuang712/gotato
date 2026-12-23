package window

import (
	"slices"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
)

// planState is how the plan the Agent reported stands.
type planState int

const (
	planPending planState = iota
	planRunning
	planBlocked
	planStopped
	planDone
)

// plan is what the expanded progress shows of the Agent's last report. now is
// the place of the step under way, or else of the first blocked one, or -1.
type plan struct {
	steps  []numberedStep
	status string
	state  planState
	done   int
	now    int
}

// plan reads the plan of the open conversation.
func (c *conversations) plan() plan {
	sem := c.semantic()
	p := plan{steps: c.numberedSteps(), status: sem.Status, done: sem.Done(), now: stepAt(sem.Steps, contract.StepInProgress)}
	if p.now < 0 {
		p.now = stepAt(sem.Steps, contract.StepBlocked)
	}
	p.state = planStateOf(p, c.runShown())
	if p.state == planDone {
		p.now = -1
	}
	return p
}

// stepAt is the place of the first step in a state, or -1.
func stepAt(steps []contract.Step, state contract.StepState) int {
	return slices.IndexFunc(steps, func(st contract.Step) bool { return st.State == state })
}

// planStateOf is how a plan stands: a finished one stays so, one whose Run the
// person stopped is stopped, and any other is what its step now says. A step in
// progress is under way only while its Run goes.
func planStateOf(p plan, run timeline.Run) planState {
	switch {
	case len(p.steps) > 0 && p.done == len(p.steps):
		return planDone
	case run.Status == core.RunStatusCanceled:
		return planStopped
	case p.now < 0:
		return planPending
	case p.steps[p.now].step.State == contract.StepBlocked:
		return planBlocked
	case !run.Running:
		return planStopped
	default:
		return planRunning
	}
}

// runShown is the last Run of the open conversation as it stands on screen, and
// none while the person looks at another version, in which no Run goes.
func (c *conversations) runShown() timeline.Run {
	if cv := c.current(); cv != nil && !cv.elsewhere() {
		return cv.state().Run()
	}
	return timeline.Run{}
}

func samePlan(x, y plan) bool {
	return x.state == y.state && x.now == y.now && x.status == y.status && slices.Equal(x.steps, y.steps)
}

// heading is what stands large over the lists: the step under way, or that all
// are done.
func (p plan) heading() string {
	switch {
	case p.state == planDone:
		return "All steps complete"
	case p.now >= 0:
		return p.steps[p.now].step.Label
	default:
		return ""
	}
}

// where is the steps of the plan that keep holds for.
func (p plan) where(keep func(numberedStep) bool) []numberedStep {
	return slices.DeleteFunc(slices.Clone(p.steps), func(n numberedStep) bool { return !keep(n) })
}

// blocked is the blocked steps that are not the heading.
func (p plan) blocked() []numberedStep {
	return p.where(func(n numberedStep) bool { return n.step.State == contract.StepBlocked && n.at != p.now })
}

// next is the steps still to come.
func (p plan) next() []numberedStep {
	return p.where(func(n numberedStep) bool {
		return n.step.State != contract.StepDone && n.step.State != contract.StepBlocked && n.at != p.now
	})
}

// completed is the steps that are done.
func (p plan) completed() []numberedStep {
	return p.where(func(n numberedStep) bool { return n.step.State == contract.StepDone })
}
