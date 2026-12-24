package harness

import (
	"fmt"
	"maps"
	"slices"
	"sync"

	"github.com/jinhuang712/gotato/harness/internal/keylock"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

// personHold and agentHold name the pause of the Session id that a person, or
// the Agent that spawned it, asked for. The name is the key the Runner holds
// each Run of the pause under, so neither lifts the other's.
func personHold(id string) string { return "human/" + id }
func agentHold(id string) string  { return "agent/" + id }

// holdPhase is how far a pause is towards its end.
type holdPhase int

const (
	holdInForce holdPhase = iota
	// holdOver is a pause that leavePauses or retryLift is to lift. One under the
	// same name that comes before that takes it over (pauses.open).
	holdOver
	// holdOverWithRoot is over because its root went idle here, so the other
	// Daemons lift it too.
	holdOverWithRoot
)

// hold is one pause.
type hold struct {
	// root is the Session it was asked of.
	root string
	// owner is the Session whose Agent asked for it, empty for a person.
	owner string
	// held are the Sessions at work that it holds: root, when it was at work,
	// and helpers under it.
	held  map[string]bool
	phase holdPhase
}

// byPerson reports whether a person asked for the pause.
func (h *hold) byPerson() bool { return h.owner == "" }

// closeIn has the pause be over in phase, unless it is over for more already.
func (h *hold) closeIn(phase holdPhase) { h.phase = max(h.phase, phase) }

// pauses are the pauses in force here, and which Runs they hold. They are kept
// in memory alone, as the Runs they hold are.
// [CONCURRENCY] mu comes before sessionBook.mu, the one lock taken while it is held: what a method asks meanwhile, such as atWork, reads the sessionBook alone.
type pauses struct {
	mu    sync.Mutex
	holds map[string]*hold
	// begun is the last Run of each Session at work that is known to have started.
	begun map[string]models.RunID
	// changing lets one change of a pause at a time reach the Runner, which mu
	// is not held for.
	changing keylock.Locks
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
	desk  keylock.Locks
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
		if hold.phase == holdInForce && slices.ContainsFunc(ids, func(id string) bool { return hold.held[id] }) {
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
			held, byPerson = true, byPerson || hold.byPerson()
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
	return hold != nil && hold.phase != holdInForce
}

// takeBack ends a request for the pause name that came to made and then failed,
// with the Runs it held let go. One that was over before the request is so again,
// and still to be lifted: it holds nothing any more, and is of the same owner.
func (p *pauses) takeBack(name string, made pauseMade) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if made.was == holdInForce {
		delete(p.holds, name)
		return
	}
	clear(p.holds[name].held)
	p.holds[name].closeIn(made.was)
}

// reclose is takeBack for a request that could not let go of its Runs: what is in
// force stays, but one that was over before is over again, with all it holds.
func (p *pauses) reclose(name string, made pauseMade) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.holds[name].closeIn(made.was)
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
	if hold := p.holds[name]; hold != nil && hold.phase != holdInForce {
		return false
	}
	delete(p.retrying, name)
	return true
}

// holdPending hides name from Status.Paused while pauseRuns or pauseDesk is in
// flight, unless name is already advertised, and returns a cleanup that exposes
// it again.
func (p *pauses) holdPending(name string) func() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.isShownLocked(name) {
		return func() {}
	}
	p.pending[name]++
	var once sync.Once
	return func() {
		once.Do(func() {
			p.mu.Lock()
			p.pending[name]--
			if p.pending[name] == 0 {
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
		if p.isShownLocked(name) {
			roots = append(roots, hold.root)
		}
	}
	slices.Sort(roots)
	return roots
}

// isShownLocked reports whether personPaused lists the pause name; the caller
// holds mu.
func (p *pauses) isShownLocked(name string) bool {
	h := p.holds[name]
	return h != nil && h.byPerson() && h.phase == holdInForce && p.pending[name] == 0 && h.held[h.root]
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

// open puts a pause in force, as Harness.openHold says. atWork reports whether a
// Session is at work here.
func (p *pauses) open(name, root, owner string, atWork func(id string) bool) (made pauseMade, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	// [LIVENESS] looked at under mu, so the end of the owner's work comes after and ends the pause, which nobody else would lift.
	if owner != "" && !atWork(owner) {
		return pauseMade{}, host.ErrNoRun
	}
	now := p.holds[name]
	if now == nil {
		made.isNew = true
		now = &hold{root: root, owner: owner, held: map[string]bool{}}
		p.holds[name] = now
	} else {
		made = pauseMade{isNew: now.phase != holdInForce, was: now.phase}
	}
	now.phase = holdInForce
	if atWork(root) {
		now.held[root] = true
	}
	return made, nil
}

// add adds those of ids that joins says to, to a pause in force. It passes by one
// that is being made independent.
func (p *pauses) add(name string, ids []string, joins func(id string) bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, id := range ids {
		// [LIVENESS] looked at under mu, so the end of its work comes after and takes it out: an idle Session that stays held would hold its next Run.
		if !p.detaching[id] && joins(id) {
			p.holds[name].held[id] = true
		}
	}
}

// noteStarted notes run as the one of the Session that goes, once the Run before
// it had ended.
func (p *pauses) noteStarted(id string, before, run models.RunID, atWork func(id string) bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	last, known := p.begun[id]
	// [CONCURRENCY] Events are read late: that of an older Run does not take the place of a later one, and none is noted once leave forgot the Session, which would keep it.
	if atWork(id) && (!known || last == before) {
		p.begun[id] = run
	}
}

// leave forgets a Session as end has it go idle, and marks and names the pauses
// that are over with it: those it owned or was the root of, and any that holds
// nothing any more.
// [CONCURRENCY] all in one step, or the pause of a Run admitted in between would end with the Run before it. The pauses go first, so the Session is not seen free before they are over.
func (p *pauses) leave(id string, end func()) (over []string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	defer end()
	delete(p.begun, id)
	for name, hold := range p.holds {
		held := hold.held[id]
		delete(hold.held, id)
		switch {
		case held && hold.root == id:
			hold.phase = holdOverWithRoot
		case hold.owner == id, held && len(hold.held) == 0:
			hold.closeIn(holdOver)
		default:
			continue
		}
		over = append(over, name)
	}
	return over
}
