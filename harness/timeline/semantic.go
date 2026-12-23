package timeline

import (
	"cmp"
	"encoding/json"
	"slices"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
)

// Semantic is the state the Agent reports through update_session, as the
// tool accepted it.
type Semantic struct {
	Title, Status string
	Steps         []contract.Step
}

// Done returns the number of steps in state done.
func (m Semantic) Done() int { return stepsDone(m.Steps) }

// stepsDone is the number of steps in state done.
func stepsDone(steps []contract.Step) int {
	n := 0
	for _, step := range steps {
		if step.State == contract.StepDone {
			n++
		}
	}
	return n
}

// updateOf reads the arguments of one update_session call. Arguments that do
// not parse say nothing.
func updateOf(args []byte) contract.SessionUpdate {
	var u contract.SessionUpdate
	if json.Unmarshal(args, &u) != nil {
		return contract.SessionUpdate{}
	}
	return u
}

// with is m with what one update_session call reported: an empty list of steps
// clears them, and no list keeps them.
func (m Semantic) with(u contract.SessionUpdate) Semantic {
	m.Title, m.Status = cmp.Or(u.Title, m.Title), cmp.Or(u.Status, m.Status)
	if u.Steps != nil {
		m.Steps = slices.Clone(u.Steps)
	}
	return m
}

// report is one report of the Agent, at the Event number: what it said, and
// all the Agent had reported by then.
type report struct {
	number   uint64
	at       time.Time
	update   contract.SessionUpdate
	semantic Semantic
}

// reported folds in one report the tool accepted.
func (s *State) reported(u contract.SessionUpdate, at time.Time) {
	s.semantic = s.semantic.with(u)
	r := report{number: s.head, at: at, update: u, semantic: s.semantic}
	s.past.reports = append(s.past.reports, r)
	s.plans.take(r)
}
