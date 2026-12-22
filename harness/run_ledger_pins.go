package harness

import (
	"context"
	"fmt"
	"sync"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

// This file is what a runLedger keeps beside the marks of the Runs: what an
// admission pins, the servers a Run holds, who owns the scope of a Session, and
// the letters left for its next Run.

// withAdmission has visit read or change the Run admission of the Session, and
// reports false when there is none.
// [CONCURRENCY] visit runs under mu: it takes no lock and reads no file or store.
func (l *runLedger) withAdmission(id string, visit func(*runAdmission)) (admitted bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	admit := l.admissions[id]
	if admit == nil {
		return false
	}
	visit(admit)
	return true
}

// setMCPPin gives the Run about to start the servers of held, and returns what
// takes them from the Session again.
func (l *runLedger) setMCPPin(id string, held ToolPin) func() {
	pin := &mcpRunPin{held: held, servers: map[string]ToolServer{}}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.mcpPins[id] = pin
	return func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		if l.mcpPins[id] == pin {
			delete(l.mcpPins, id)
		}
	}
}

// mcpPin is what the Run of the Session holds of the servers, or nil.
func (l *runLedger) mcpPin(id string) *mcpRunPin {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.mcpPins[id]
}

// noteListed keeps in pin what each server of names listed, in their order, and
// returns the servers it has listed by now without those of off.
func (l *runLedger) noteListed(pin *mcpRunPin, names []string, found []ToolServer, off []string) []ToolServer {
	l.mu.Lock()
	defer l.mu.Unlock()
	for i, name := range names {
		pin.servers[name] = found[i]
	}
	return pin.listed(off)
}

// mcpServers are the servers the Run of the Session has listed, without those of
// off, and none when no Run goes.
func (l *runLedger) mcpServers(id string, off []string) []ToolServer {
	l.mu.Lock()
	defer l.mu.Unlock()
	if pin := l.mcpPins[id]; pin != nil {
		return pin.listed(off)
	}
	return nil
}

// tryClaimScope claims the scope of a Session for a change of its workspace, and
// returns what gives it back. It reports false when a Run or another change has
// it.
func (l *runLedger) tryClaimScope(id string) (func(), bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, running := l.running[id]; running {
		return nil, false
	}
	if _, admitted := l.admissions[id]; admitted {
		return nil, false
	}
	if _, busy := l.scopeBusy[id]; busy {
		return nil, false
	}
	return l.claimScopeLocked(id), true
}

// waitClaimScope claims the scope of a Session for its reserved Run once whoever
// has it lets go, and returns what gives it back.
func (l *runLedger) waitClaimScope(ctx context.Context, id string) (func(), error) {
	for {
		unlock, busy := l.claimScope(id)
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

// claimScope claims the scope of a Session, or returns the channel closed once
// whoever has it lets go.
func (l *runLedger) claimScope(id string) (unlock func(), busy <-chan struct{}) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if ch, taken := l.scopeBusy[id]; taken {
		return nil, ch
	}
	return l.claimScopeLocked(id), nil
}

// claimScopeLocked marks the scope as taken; the caller holds mu.
func (l *runLedger) claimScopeLocked(id string) func() {
	ch := make(chan struct{})
	l.scopeBusy[id] = ch
	return sync.OnceFunc(func() {
		l.mu.Lock()
		if l.scopeBusy[id] == ch {
			delete(l.scopeBusy, id)
		}
		l.mu.Unlock()
		close(ch)
	})
}

// claimStop claims the letter of a Run's stop. It reports false when it was
// claimed before; the caller that claims it closes done.
func (l *runLedger) claimStop(id string, run models.RunID) (done chan struct{}, claimed bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if letter, ok := l.stops[id]; ok && letter.run == run {
		return letter.done, false
	}
	done = make(chan struct{})
	l.stops[id] = stopLetter{run: run, done: done}
	return done, true
}

// keepClosed keeps a Segment for the Session's next Run, unless a Run of it is
// under way.
func (l *runLedger) keepClosed(id string, segment core.Segment) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.running[id] == "" {
		l.closed[id] = append(l.closed[id], segment)
	}
}

// takeClosed returns the Segments kept for the Session's next Run, and keeps
// them no longer.
func (l *runLedger) takeClosed(id string) []core.Segment {
	l.mu.Lock()
	defer l.mu.Unlock()
	closed := l.closed[id]
	delete(l.closed, id)
	return closed
}
