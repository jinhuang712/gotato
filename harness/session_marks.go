package harness

import (
	"context"
	"fmt"
	"sync"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

// This file is what a sessionBook keeps beside the facts and the state of the
// Runs: the servers of an admitted Run, who owns the scope of a Session, the
// letters left for its next Run, what it did without a person, and whether it is
// settled.

// mcpPin is what the Run of the Session holds of the servers, or nil.
func (b *sessionBook) mcpPin(id string) (pin *mcpRunPin) {
	b.withRun(id, func(run *inFlight) { pin = run.mcp })
	return pin
}

// noteListed keeps in pin what each server of names listed, in their order, and
// returns the servers it has listed by now without those of off.
func (b *sessionBook) noteListed(pin *mcpRunPin, names []string, found []ToolServer, off []string) []ToolServer {
	b.mu.Lock()
	defer b.mu.Unlock()
	for i, name := range names {
		pin.servers[name] = found[i]
	}
	return pin.listed(off)
}

// mcpServers are the servers the Run of the Session has listed, without those of
// off, and none when no Run goes.
func (b *sessionBook) mcpServers(id string, off []string) (servers []ToolServer) {
	b.withRun(id, func(run *inFlight) {
		if run.mcp != nil {
			servers = run.mcp.listed(off)
		}
	})
	return servers
}

// tryClaimScope claims the scope of a Session for a change of its workspace, and
// returns what gives it back. It reports false when a Run or another change has
// it.
func (b *sessionBook) tryClaimScope(id string) (unlock func(), claimed bool) {
	b.edit(id, func(e *sessionEntry) {
		if e.scope == nil && e.inFlight == nil {
			unlock = b.claimScope(id, e)
		}
	})
	return unlock, unlock != nil
}

// waitClaimScope claims the scope of a Session for its reserved Run once whoever
// has it lets go, and returns what gives it back.
func (b *sessionBook) waitClaimScope(ctx context.Context, id string) (func(), error) {
	for {
		var unlock func()
		var busy <-chan struct{}
		b.edit(id, func(e *sessionEntry) {
			if busy = e.scope; busy == nil {
				unlock = b.claimScope(id, e)
			}
		})
		if unlock != nil {
			return unlock, nil
		}
		select {
		case <-busy:
		case <-ctx.Done():
			return nil, fmt.Errorf("harness: wait for scope mutation: %w", ctx.Err())
		}
	}
}

// claimScope marks the scope of e, the entry of the Session, as taken; the caller
// holds mu. What it returns gives the scope back, once.
func (b *sessionBook) claimScope(id string, e *sessionEntry) (unlock func()) {
	scope := make(chan struct{})
	e.scope = scope
	return sync.OnceFunc(func() {
		b.edit(id, func(e *sessionEntry) { e.scope = nil })
		close(scope)
	})
}

// stopLetter is the letter of one Run's stop. done is closed once the letter
// is in the Record, or once it will not be written.
type stopLetter struct {
	run  models.RunID
	done chan struct{}
}

// isBeingWritten reports whether somebody claimed the letter and did not hand it
// over yet.
func (l stopLetter) isBeingWritten() bool {
	if l.done == nil {
		return false
	}
	select {
	case <-l.done:
		return false
	default:
		return true
	}
}

// claimStop claims the letter of a Run's stop. It reports false when it was
// claimed before; the caller that claims it closes done.
func (b *sessionBook) claimStop(id string, run models.RunID) (done chan struct{}, claimed bool) {
	b.edit(id, func(e *sessionEntry) {
		if claimed = e.left.stop.done == nil || e.left.stop.run != run; claimed {
			e.left.stop = stopLetter{run: run, done: make(chan struct{})}
		}
		done = e.left.stop.done
	})
	return done, claimed
}

// keepClosed keeps a Segment for the Session's next Run, unless a Run of it is
// under way.
func (b *sessionBook) keepClosed(id string, segment core.Segment) {
	b.edit(id, func(e *sessionEntry) {
		if e.inFlight == nil || e.inFlight.run == "" {
			e.left.closed = append(e.left.closed, segment)
		}
	})
}

// takeClosed returns the Segments kept for the Session's next Run, and keeps
// them no longer.
func (b *sessionBook) takeClosed(id string) (closed []core.Segment) {
	b.edit(id, func(e *sessionEntry) { closed, e.left.closed = e.left.closed, nil })
	return closed
}

// takeActivity counts one more thing the Session is started for without a person,
// and reports false when it is over the cap.
func (b *sessionBook) takeActivity(id string) (within bool) {
	b.edit(id, func(e *sessionEntry) {
		if within = e.alone.acts < maxAutoActivity; within {
			e.alone.acts++
		}
	})
	return within
}

// noteWoken notes that a report or a peer started a Run of the Session.
func (b *sessionBook) noteWoken(id string) {
	b.edit(id, func(e *sessionEntry) { e.alone.woken = true })
}

// mayExpectReport reports whether the Session may start one more background
// helper. The report of one started without a person wakes the Session again,
// so it counts as autonomous activity, and none is started past the cap.
func (b *sessionBook) mayExpectReport(id string) bool {
	woken := false
	b.read(id, func(e *sessionEntry) { woken = e.alone.woken })
	return !woken || b.takeActivity(id)
}

// activeAlone lists the Sessions that did something since a person last wrote to
// them.
func (b *sessionBook) activeAlone() []string {
	return b.idsOf(func(e *sessionEntry) bool { return e.alone.acts > 0 })
}

// forgiveActs lets the Session be started without a person as often as at first.
func (b *sessionBook) forgiveActs(id string) {
	b.edit(id, func(e *sessionEntry) { e.alone.acts = 0 })
}

// wroteTo notes that a person wrote to the Session.
func (b *sessionBook) wroteTo(id string) {
	b.edit(id, func(e *sessionEntry) { e.alone = aloneTime{} })
}

// isSettled reports whether the Session was settled and ran nowhere else since.
func (b *sessionBook) isSettled(id string) (settled bool) {
	b.read(id, func(e *sessionEntry) { settled = e.settled })
	return settled
}

// noteSettled notes that the Session is settled.
func (b *sessionBook) noteSettled(id string) {
	b.edit(id, func(e *sessionEntry) { e.settled = true })
}

// unsettle has the Session settled again: another Daemon ran it since, and may
// have left a Run running.
func (b *sessionBook) unsettle(id string) {
	b.edit(id, func(e *sessionEntry) { e.settled = false })
}

// beginWait notes that a retry waits for the last holder of the Session to lapse,
// and reports false when one does already.
func (b *sessionBook) beginWait(id string) (begun bool) {
	b.edit(id, func(e *sessionEntry) { begun, e.waiting = !e.waiting, true })
	return begun
}

// endWait notes that no retry waits for the Session any more.
func (b *sessionBook) endWait(id string) {
	b.edit(id, func(e *sessionEntry) { e.waiting = false })
}
