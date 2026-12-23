package harness

import (
	"context"
	"fmt"
	"sync"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
)

// This file is what a runLedger keeps beside the state of the Runs: what an
// admitted Run was started with, who owns the scope of a Session, and the
// letters left for its next Run.

// withRun has visit read or change what is in flight of the Session, and reports
// false when that is nothing.
// [CONCURRENCY] visit runs under mu: it takes no lock and reads no file or store.
func (l *runLedger) withRun(id string, visit func(*inFlight)) (admitted bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	entry := l.inFlight[id]
	if entry == nil {
		return false
	}
	visit(entry)
	return true
}

// mcpPin is what the Run of the Session holds of the servers, or nil.
func (l *runLedger) mcpPin(id string) (pin *mcpRunPin) {
	l.withRun(id, func(entry *inFlight) { pin = entry.mcp })
	return pin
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
func (l *runLedger) mcpServers(id string, off []string) (servers []ToolServer) {
	l.withRun(id, func(entry *inFlight) {
		if entry.mcp != nil {
			servers = entry.mcp.listed(off)
		}
	})
	return servers
}

// tryClaimScope claims the scope of a Session for a change of its workspace, and
// returns what gives it back. It reports false when a Run or another change has
// it.
func (l *runLedger) tryClaimScope(id string) (func(), bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, busy := l.scopeBusy[id]; busy || l.inFlight[id] != nil {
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
	if l.runOfLocked(id) == "" {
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
