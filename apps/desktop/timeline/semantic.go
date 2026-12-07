package timeline

import (
	"encoding/json"

	"github.com/jinhuang712/gotato/harness/contract"
)

// StepState is where one step of the Agent's Progress stands: one of the four
// states the Agent reports, kept as it reported it.
type StepState string

// The states of a Step.
const (
	StepPending    = StepState(contract.StepPending)
	StepInProgress = StepState(contract.StepInProgress)
	StepDone       = StepState(contract.StepDone)
	StepBlocked    = StepState(contract.StepBlocked)
)

// Step is one line of the Agent's Progress.
type Step struct {
	Label string
	State StepState
}

// Semantic is the state the Agent reports through update_session, as the
// tool accepted it.
type Semantic struct {
	Title, Status string
	Steps         []Step
}

// Done returns the number of steps in state done.
func (m Semantic) Done() int {
	n := 0
	for _, step := range m.Steps {
		if step.State == StepDone {
			n++
		}
	}
	return n
}

// update folds the arguments of one update_session call the tool accepted
// in: an empty list of steps clears them, and no list keeps them. Arguments
// that do not parse change nothing.
func (m *Semantic) update(args []byte) {
	var u contract.SessionUpdate
	if json.Unmarshal(args, &u) != nil {
		return
	}
	if u.Title != "" {
		m.Title = u.Title
	}
	if u.Status != "" {
		m.Status = u.Status
	}
	if u.Steps != nil {
		m.Steps = make([]Step, len(u.Steps))
		for i, step := range u.Steps {
			m.Steps[i] = Step{Label: step.Label, State: StepState(step.State)}
		}
	}
}
