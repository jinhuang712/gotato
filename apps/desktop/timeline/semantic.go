package timeline

import (
	"encoding/json"

	"github.com/jinhuang712/gotato/apps/desktop/contract"
	"github.com/jinhuang712/gotato/gotato"
)

// StepState is where one step of the Agent's Progress stands: the four states
// the Agent reports, and StepInterrupted, which code sets.
type StepState string

// The states of a Step.
const (
	StepPending    = StepState(contract.StepPending)
	StepInProgress = StepState(contract.StepInProgress)
	StepDone       = StepState(contract.StepDone)
	StepBlocked    = StepState(contract.StepBlocked)
	// StepInterrupted is a step that was in progress when its Run ended any
	// way but completed.
	StepInterrupted StepState = "interrupted"
)

// Step is one line of the Agent's Progress.
type Step struct {
	Label string
	State StepState
}

// Semantic is the state the Agent reports through update_session, reconciled
// with how its Runs ended.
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

// update folds the arguments of one update_session call in. Arguments that do
// not parse change nothing.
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
	if len(u.Steps) > 0 {
		m.Steps = make([]Step, len(u.Steps))
		for i, step := range u.Steps {
			m.Steps[i] = Step{Label: step.Label, State: StepState(step.State)}
		}
	}
}

// reconcile overrides stale steps when a Run ends: a step still in progress is
// done when the Run completed, and interrupted otherwise.
func (m *Semantic) reconcile(status gotato.RunStatus) {
	to := StepInterrupted
	if status == gotato.RunStatusCompleted {
		to = StepDone
	}
	for i := range m.Steps {
		if m.Steps[i].State == StepInProgress {
			m.Steps[i].State = to
		}
	}
}
