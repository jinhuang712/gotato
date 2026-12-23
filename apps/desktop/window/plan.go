package window

import (
	"fmt"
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
	planStates
)

// plan is what the Agent last reported it will do, and how far it is. Every view
// of the progress reads it here.
type plan struct {
	steps  []contract.Step
	status string
	state  planState
	// at is the place of the step under way, or else of the first blocked one,
	// or -1.
	at int
}

// planOf reads the plan in what the Agent reported, and how it stands in run.
func planOf(sem timeline.Semantic, run timeline.Run) plan {
	p := plan{steps: sem.Steps, status: sem.Status, at: stepAt(sem.Steps, contract.StepInProgress)}
	if p.at < 0 {
		p.at = stepAt(sem.Steps, contract.StepBlocked)
	}
	p.state = p.stateIn(run)
	if p.state == planDone {
		p.at = -1
	}
	return p
}

// plan is the plan of the open conversation, and one with no steps in a new one.
// A binding that calls it follows the conversation's Events.
func (c *conversations) plan() plan {
	cv := c.current()
	if cv == nil {
		return planOf(timeline.Semantic{}, timeline.Run{})
	}
	run := cv.state().Run()
	if cv.elsewhere() {
		// No Run goes in another version of the conversation.
		run = timeline.Run{}
	}
	return planOf(cv.shown().Semantic, run)
}

// stepAt is the place of the first step in a state, or -1.
func stepAt(steps []contract.Step, state contract.StepState) int {
	return slices.IndexFunc(steps, func(st contract.Step) bool { return st.State == state })
}

// stateIn is how the plan stands in run: a finished one stays so, one whose Run
// the person stopped is stopped, and any other is what its step now says. A step
// in progress is under way only while its Run goes.
func (p plan) stateIn(run timeline.Run) planState {
	count := p.count()
	switch {
	case count.of > 0 && count.done == count.of:
		return planDone
	case run.Status == core.RunStatusCanceled:
		return planStopped
	case p.at < 0:
		return planPending
	case p.steps[p.at].State == contract.StepBlocked:
		return planBlocked
	case !run.Running:
		return planStopped
	default:
		return planRunning
	}
}

func samePlan(x, y plan) bool {
	return x.state == y.state && x.at == y.at && x.status == y.status && slices.Equal(x.steps, y.steps)
}

// heading is what stands large over the lists: the step under way, or that all
// are done.
func (p plan) heading() string {
	switch {
	case p.state == planDone:
		return "All steps complete"
	case p.at >= 0:
		return p.steps[p.at].Label
	default:
		return ""
	}
}

// cardStep is the place of the one step a card has room for: the step under way,
// or else the first that is not done, or the last.
func (p plan) cardStep() int {
	if at := stepAt(p.steps, contract.StepInProgress); at >= 0 {
		return at
	}
	if at := slices.IndexFunc(p.steps, func(st contract.Step) bool { return st.State != contract.StepDone }); at >= 0 {
		return at
	}
	return max(0, len(p.steps)-1)
}

// inCard is that step, and none without steps.
func (p plan) inCard() contract.Step {
	if len(p.steps) == 0 {
		return contract.Step{}
	}
	return p.steps[p.cardStep()]
}

func (p plan) count() stepCount { return countOf(p.steps) }

// stepCount is how many steps of a plan are done, of all of them.
type stepCount struct{ done, of int }

func countOf(steps []contract.Step) stepCount {
	return stepCount{timeline.Semantic{Steps: steps}.Done(), len(steps)}
}

// The forms a stepCount is written in: beside a title, at the end of a line of
// a small card, and in a sentence.
func (n stepCount) spaced() string { return fmt.Sprintf("%d / %d", n.done, n.of) }
func (n stepCount) tight() string  { return fmt.Sprintf("%d/%d", n.done, n.of) }
func (n stepCount) words() string  { return fmt.Sprintf("%d of %d", n.done, n.of) }

// numberedStep is a step of a plan with its place among the steps, which keys
// its row.
type numberedStep struct {
	at   int
	step contract.Step
}

// numbered is the steps, each with its place.
func (p plan) numbered() []numberedStep {
	out := make([]numberedStep, len(p.steps))
	for i, st := range p.steps {
		out[i] = numberedStep{i, st}
	}
	return out
}

// where is the steps of the plan that keep holds for.
func (p plan) where(keep func(numberedStep) bool) []numberedStep {
	return slices.DeleteFunc(p.numbered(), func(n numberedStep) bool { return !keep(n) })
}

// blocked is the blocked steps that are not the heading.
func (p plan) blocked() []numberedStep {
	return p.where(func(n numberedStep) bool { return n.step.State == contract.StepBlocked && n.at != p.at })
}

// next is the steps still to come.
func (p plan) next() []numberedStep {
	return p.where(func(n numberedStep) bool {
		return n.step.State != contract.StepDone && n.step.State != contract.StepBlocked && n.at != p.at
	})
}

// completed is the steps that are done.
func (p plan) completed() []numberedStep {
	return p.where(func(n numberedStep) bool { return n.step.State == contract.StepDone })
}
