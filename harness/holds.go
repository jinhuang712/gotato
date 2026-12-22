package harness

import (
	"fmt"
	"maps"
	"slices"
	"sync"

	"github.com/jinhuang712/gotato/models"
)

// This file keeps which pauses are in force and what each holds.

// personHold and agentHold name the pause of the Session id that a person, or
// the Agent that spawned it, asked for. The name is the key the Runner holds
// each Run of the pause under, so neither lifts the other's.
func personHold(id string) string { return "human/" + id }
func agentHold(id string) string  { return "agent/" + id }

// hold is one pause in force.
type hold struct {
	// root is the Session it was asked of.
	root string
	// owner is the Session whose Agent asked for it, empty for a person.
	owner string
	// held are the Sessions at work that it holds: root, when it was at work,
	// and helpers under it.
	held map[string]bool
	// closing says that the pause is over and leavePauses is to lift it. A pause
	// under the same name that comes before that takes it over (openHold).
	// rootEnded says the closure came from root itself going idle here.
	closing   bool
	rootEnded bool
}

// pauses are the pauses in force here. They are kept in memory alone, as the
// Runs they hold are.
type pauses struct {
	mu    sync.Mutex
	holds map[string]*hold
	// begun is the last Run of each Session at work that is known to have started.
	begun map[string]models.RunID
	// changing lets one change of a pause at a time reach the Runner, which mu
	// is not held for.
	changing keyedLocker
	// detaching are the helpers that are being made independent. No pause of the
	// Session one leaves takes hold of it meanwhile.
	detaching map[string]bool
	// retrying are the pauses that retryLift is to lift.
	retrying map[string]bool
	// pending counts in-flight pause operations (local pauseRuns or desk
	// fan-out) hiding name from Status.Paused until committed.
	pending map[string]int
	// desk lets one change of a person's pause of a Session at a time reach this
	// Daemon and the others. It is taken before changing, and never for a request
	// that another Daemon sent.
	desk  keyedLocker
	watch coalescer
}

func newPauses() pauses {
	return pauses{
		holds:     map[string]*hold{},
		begun:     map[string]models.RunID{},
		detaching: map[string]bool{},
		retrying:  map[string]bool{},
		pending:   map[string]int{},
	}
}

// begin notes the Run of id that comes to a model call, and reports whether any
// pause is in force.
func (p *pauses) begin(id string, run models.RunID) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.begun[id] = run
	return len(p.holds) > 0
}

// over names the pauses in force that hold any of ids.
func (p *pauses) over(ids []string) []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	var names []string
	for name, hold := range p.holds {
		if !hold.closing && slices.ContainsFunc(ids, func(id string) bool { return hold.held[id] }) {
			names = append(names, name)
		}
	}
	return names
}

// holding reports whether a pause holds the Session, and whether a person's does.
func (p *pauses) holding(id string) (held, byPerson bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.holdingLocked(id)
}

// holdingLocked is holding for a caller that holds mu.
func (p *pauses) holdingLocked(id string) (held, byPerson bool) {
	for _, hold := range p.holds {
		if hold.held[id] {
			held, byPerson = true, byPerson || hold.owner == ""
		}
	}
	return held, byPerson
}

// runsOf returns the begun Run of each Session the pause name holds, and
// whether it holds any Session at all.
func (p *pauses) runsOf(name string) (runs map[string]models.RunID, held bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	hold := p.holds[name]
	if hold == nil {
		return nil, false
	}
	runs = maps.Clone(p.begun)
	maps.DeleteFunc(runs, func(id string, _ models.RunID) bool { return !hold.held[id] })
	return runs, len(hold.held) > 0
}

// isClosing reports whether the pause name is over and still to be lifted.
func (p *pauses) isClosing(name string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	hold := p.holds[name]
	return hold != nil && hold.closing
}

// reclose says of the pause name of root that it is over after all and still to
// be lifted.
func (p *pauses) reclose(name, root string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.holds[name] == nil {
		p.holds[name] = &hold{root: root, held: map[string]bool{}}
	}
	p.holds[name].closing = true
}

// beginRetry marks the pause name for retryLift, and reports false when it is
// marked already.
func (p *pauses) beginRetry(name string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.retrying[name] {
		return false
	}
	p.retrying[name] = true
	return true
}

// endRetry takes the mark of beginRetry back, and reports false when the pause
// is still to be lifted.
func (p *pauses) endRetry(name string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if hold := p.holds[name]; hold != nil && hold.closing {
		return false
	}
	delete(p.retrying, name)
	return true
}

// recloseRoot says of the pause name of root that root ended and its pause is
// still to be lifted everywhere.
func (p *pauses) recloseRoot(name, root string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.holds[name] == nil {
		p.holds[name] = &hold{root: root, held: map[string]bool{}}
	}
	p.holds[name].closing = true
	p.holds[name].rootEnded = true
}

// holdPending hides name from Status.Paused while pauseRuns or pauseDesk is in
// flight, unless name is already advertised, and returns a cleanup that exposes
// it again.
func (p *pauses) holdPending(name string) func() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if h := p.holds[name]; h != nil && h.owner == "" && !h.closing && p.pending[name] == 0 && h.held[h.root] {
		return func() {}
	}
	p.pending[name]++
	var once sync.Once
	return func() {
		once.Do(func() {
			p.mu.Lock()
			if p.pending[name]--; p.pending[name] <= 0 {
				delete(p.pending, name)
			}
			p.mu.Unlock()
		})
	}
}

// personPaused lists the Sessions at work here that a person paused with the
// helpers under them, sorted. It leaves out one that was idle by then, whose
// next Run and helpers its pause does not hold, and one whose pause has not
// settled yet.
func (p *pauses) personPaused() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	var roots []string
	for name, hold := range p.holds {
		if hold.owner == "" && !hold.closing && p.pending[name] == 0 && hold.held[hold.root] {
			roots = append(roots, hold.root)
		}
	}
	slices.Sort(roots)
	return roots
}

// isDetaching reports whether the Session is being made independent.
func (p *pauses) isDetaching(id string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.detaching[id]
}

// beginDetach keeps the pauses of the Session that the helper id leaves from
// taking hold of it, until endDetach. It refuses one that a pause holds.
func (p *pauses) beginDetach(id string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.refusesDetachLocked(id); err != nil {
		return err
	}
	p.detaching[id] = true
	return nil
}

// refusesDetach says why a Session that a pause holds cannot be made independent.
func (p *pauses) refusesDetach(id string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.refusesDetachLocked(id)
}

// refusesDetachLocked is refusesDetach for a caller that holds mu.
func (p *pauses) refusesDetachLocked(id string) error {
	switch held, byPerson := p.holdingLocked(id); {
	case byPerson:
		return errPausedByUser
	case held:
		// [LIVENESS] its parent could not resume it once it is no helper.
		return models.ErrorOf(models.CodeInvalidState, fmt.Sprintf("harness: session %s is paused; resume it before you detach it", id))
	}
	return nil
}

func (p *pauses) endDetach(id string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.detaching, id)
}

func (p *pauses) remove(name string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.holds, name)
}

// leaveLocked forgets a Session that goes idle, and marks and names the pauses
// that are over with it, for leavePauses: those asked of it or by it, and one
// that holds nothing any more. The caller holds mu.
func (p *pauses) leaveLocked(id string) []string {
	delete(p.begun, id)
	var over []string
	for name, hold := range p.holds {
		held := hold.held[id]
		delete(hold.held, id)
		if held && hold.root == id {
			hold.rootEnded = true
		}
		if hold.owner == id || held && (hold.root == id || len(hold.held) == 0) {
			hold.closing = true
			over = append(over, name)
		}
	}
	return over
}
