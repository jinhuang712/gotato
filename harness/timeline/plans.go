package timeline

import (
	"cmp"
	"slices"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
)

// Plan is a list of steps the Agent worked through, as it last reported it.
type Plan struct {
	// Number is that of the Event of its first report, which tells it from the
	// other plans of its Session.
	Number uint64
	// Name is the title the Agent reported while the plan stood, or else the
	// label of its first step.
	Name string
	// Status is the last status line reported while the plan stood.
	Status string
	Steps  []contract.Step
	// At is when the plan was last reported.
	At time.Time
}

// Done returns the number of steps in state done.
func (p Plan) Done() int { return stepsDone(p.Steps) }

// EarlierPlans returns the plans that stood before the present one, the newest
// first. A plan starts with a list that shares no label with the list before
// it, or that follows an empty one, and an empty list ends it. The slice is the
// State's own.
func (s *State) EarlierPlans() []Plan { return s.plans.earlier }

// plans is the Agent's plans, folded from its reports in order.
type plans struct {
	// now is the plan that stands, with no steps when none does, and title the
	// one reported for it.
	now   Plan
	title string
	// earlier are the plans before it, newest first. It is replaced and never
	// changed, since a view may hold it.
	earlier []Plan
}

// plansOf folds reports.
func plansOf(reports []report) plans {
	var p plans
	for _, r := range reports {
		p.take(r)
	}
	return p
}

// take folds in one report: its list, and then its title and its status, which
// belong to the plan that stands with it.
func (p *plans) take(r report) {
	if r.update.Steps != nil {
		p.takeSteps(r)
	}
	if len(p.now.Steps) == 0 {
		return
	}
	p.title = cmp.Or(r.update.Title, p.title)
	p.now.Name = cmp.Or(p.title, p.now.Steps[0].Label)
	p.now.Status = cmp.Or(r.update.Status, p.now.Status)
	p.now.At = r.at
}

func (p *plans) takeSteps(r report) {
	steps := r.semantic.Steps
	if shareLabel(p.now.Steps, steps) {
		p.now.Steps = steps
		return
	}
	if len(p.now.Steps) > 0 {
		p.earlier = slices.Concat([]Plan{p.now}, p.earlier)
	}
	p.now, p.title = Plan{Number: r.number, Steps: steps}, ""
}

// shareLabel reports whether a label stands in both lists.
func shareLabel(before, after []contract.Step) bool {
	return slices.ContainsFunc(after, func(st contract.Step) bool {
		return slices.ContainsFunc(before, func(old contract.Step) bool { return old.Label == st.Label })
	})
}
