package harness

import (
	"context"
	"fmt"
	"sync"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/postoffice"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"
)

// maxCachedSessions bounds clean, idle entries retained in a factsCache.
const maxCachedSessions = 4096

// factsCache holds the facts of the Sessions this Instance read, ran or
// changed.
// [CONCURRENCY] mu is a leaf: no other lock is taken, and no store is read or written, while it is held. No method is called with runLedger.mu held, and runLedger.mu is not taken in one, so neither lock is ever held inside the other.
type factsCache struct {
	mu    sync.Mutex
	items map[string]*cachedFacts
	// puts numbers what remember, reset and update put here, in order.
	puts uint64
}

// cachedFacts are the facts of one Session, with the number of the last put
// that named it.
type cachedFacts struct {
	facts

	put uint64
	// changed is the number of the last put that was a change made here and no
	// read of the store.
	changed uint64
}

// over is what read says of the Session, with what this Instance has yet to
// store. asOf is the lastPut from before the read.
func (held *cachedFacts) over(read facts, asOf uint64) facts {
	if !sameRecord(held.facts, read) {
		return read
	}
	stored := read.stored
	if held.changed > asOf {
		// [CONCURRENCY] the read may have begun before the change and does not take it back: a helper would report twice, or wake the parent it was detached from.
		stored = held.stored
	}
	read.ran = read.ran || held.ran
	read.epoch = orDefault(read.epoch, held.epoch)
	return read.with(stored, held.unstored)
}

func newFactsCache() factsCache {
	return factsCache{items: map[string]*cachedFacts{}}
}

// get returns a copy of the facts held of a Session.
// [CONCURRENCY] the copy is taken under mu, since a launch writes the facts while a tool of its Run reads them. The slice and the map in it are shared, and nobody writes in them.
func (c *factsCache) get(id string) (f facts, ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	held := c.items[id]
	if held == nil {
		return facts{}, false
	}
	return held.facts, true
}

// view lays what this Instance changed over facts read from the store, for
// something shown, without changing the cache. asOf is the lastPut from before
// the read.
func (c *factsCache) view(id string, read facts, asOf uint64) facts {
	c.mu.Lock()
	defer c.mu.Unlock()
	if held := c.items[id]; held != nil {
		return held.over(read, asOf)
	}
	return read
}

// update changes the facts held of a Session with change, and does nothing for
// a Session that has none.
// [CONCURRENCY] change runs under mu: it takes no lock, reads and writes no store, and keeps no pointer to the facts.
func (c *factsCache) update(id string, change func(*facts)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if held := c.items[id]; held != nil {
		change(&held.facts)
		c.numberLocked(held)
		held.changed = held.put
	}
}

// store notes that update is stored now.
func (c *factsCache) store(id string, update map[string]string) {
	c.update(id, func(f *facts) { *f = f.with(joined(f.stored, update), f.unstored) })
}

// note takes update for so, though no write has stored it yet.
func (c *factsCache) note(id string, update map[string]string) {
	c.update(id, func(f *facts) { *f = f.with(f.stored, joined(f.unstored, update)) })
}

// remember holds the facts read from the store under what this Instance changed
// since asOf, the lastPut from before the read, or has yet to store of the same
// Record. A read of an older Record takes the place of none. It reports whether
// the cache is over its bound since, and is to be pruned.
func (c *factsCache) remember(id string, f facts, asOf uint64) (merged facts, over bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if old := c.items[id]; old != nil {
		if !old.createdAt.IsZero() && !f.createdAt.IsZero() && f.createdAt.Before(old.createdAt) {
			// [CONCURRENCY] what is held counts as put anew, since the read may be that of a Run just admitted, whose facts prune must keep.
			c.numberLocked(old)
			return f, false
		}
		f = old.over(f, asOf)
	}
	c.putLocked(id, f)
	return f, len(c.items) > maxCachedSessions
}

// reset replaces whatever is held of a Session with f.
func (c *factsCache) reset(id string, f facts) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.putLocked(id, f)
}

// putLocked holds f for the Session under the next number. The caller holds mu.
func (c *factsCache) putLocked(id string, f facts) {
	held := &cachedFacts{facts: f}
	c.numberLocked(held)
	c.items[id] = held
}

// numberLocked gives held the next number. The caller holds mu.
func (c *factsCache) numberLocked(held *cachedFacts) {
	c.puts++
	held.put = c.puts
}

// delete drops the facts of a Session.
func (c *factsCache) delete(id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.items, id)
}

// lastPut is the number of the newest facts put here, for prune, and for a read
// of the store that begins.
func (c *factsCache) lastPut() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.puts
}

// pruneSnapshot is what prune goes by, taken before it.
type pruneSnapshot struct {
	// upTo is the number of the newest facts then: later ones stay.
	upTo uint64
	// inFlight are the Sessions with a Run in flight, whose facts stay.
	inFlight map[string]bool
	// stale reports whether a Run came that inFlight does not name. Nil is none.
	// [CONCURRENCY] prune calls it under mu, so it takes no lock.
	stale func() bool
}

// prune drops facts until the cache is within its bound. It keeps those of
// keepID, those with something yet to be stored, and those that seen says stay. It
// drops none once seen is stale: the cache stays over its bound until the next
// remember, which has it pruned anew.
func (c *factsCache) prune(keepID string, seen pruneSnapshot) {
	c.mu.Lock()
	defer c.mu.Unlock()
	// [CONCURRENCY] looked at under mu, so a Run that comes later finds the facts as if this prune were over before it.
	if seen.stale != nil && seen.stale() {
		return
	}
	for id, held := range c.items {
		if len(c.items) <= maxCachedSessions {
			return
		}
		if id == keepID || len(held.unstored) > 0 || held.put > seen.upTo || seen.inFlight[id] {
			continue
		}
		delete(c.items, id)
	}
}

// unstored returns, by Session, the facts that no write has stored whole.
func (c *factsCache) unstored() map[string]facts {
	c.mu.Lock()
	defer c.mu.Unlock()
	left := map[string]facts{}
	for id, held := range c.items {
		if len(held.unstored) > 0 {
			left[id] = held.facts
		}
	}
	return left
}

// facts returns the facts of a Session, from the cache or the store. Another
// Daemon may have changed the Session since they were read.
func (h *Harness) facts(ctx context.Context, id string) (facts, error) {
	if f, ok := h.sessions.get(id); ok {
		return f, nil
	}
	return h.readFacts(ctx, id)
}

// factsNow returns the facts of a Session as they are, for a change that goes by
// them: from the store when another Daemon may write there, unless a Run in
// flight here keeps the others out.
func (h *Harness) factsNow(ctx context.Context, id string) (facts, error) {
	if (h.multiInstance() || h.cfg.DataDir != "") && !h.isAdmitted(id) {
		return h.readFacts(ctx, id)
	}
	return h.facts(ctx, id)
}

// readFacts reads the facts of a Session from the store, and remembers them.
func (h *Harness) readFacts(ctx context.Context, id string) (facts, error) {
	asOf := h.sessions.lastPut()
	rec, err := h.openRecord(ctx, id)
	if err != nil {
		return facts{}, fmt.Errorf("harness: read session %s: %w", id, err)
	}
	return h.remember(id, h.factsOfRecord(rec), asOf), nil
}

// lostStop returns the Session's last Run when that Run was stopped and its
// notice is not in the Record. The notice waits there until the next Run, so
// one that does not wait was never written.
// [LIMITATION] the Record is read from its last Checkpoint, so a Run that a compaction followed before its Daemon stopped is not seen.
func lostStop(rec *record.Record) models.RunID {
	runs := rec.Runs()
	if len(runs) == 0 || runs[len(runs)-1].Status != core.RunStatusCanceled {
		return ""
	}
	for _, waiting := range rec.PendingNotices() {
		if waiting.Kind == postoffice.LetterRunStopped {
			return ""
		}
	}
	return runs[len(runs)-1].RunID
}

// remember caches the facts read from the store, as factsCache.remember says,
// and prunes the cache when that brings it over its bound.
func (h *Harness) remember(id string, f facts, asOf uint64) facts {
	f, over := h.sessions.remember(id, f, asOf)
	if over {
		h.pruneSessions(id)
	}
	return f
}

// pruneSessions brings the cache within its bound again, and keeps the facts of
// keepID and of every Session with a Run in flight here.
func (h *Harness) pruneSessions(keepID string) {
	h.sessions.prune(keepID, h.pruneSnapshot())
}

// pruneSnapshot says what a prune of the cache may drop as things are now.
// [CONCURRENCY] the cache and the Runs are looked at under one lock at a time, the cache first: what is put while the Runs are looked at is newer than upTo and stays. A Run marked after that look makes the snapshot stale.
func (h *Harness) pruneSnapshot() pruneSnapshot {
	upTo := h.sessions.lastPut()
	inFlight, gen := h.ledger.inFlightIDs()
	return pruneSnapshot{upTo: upTo, inFlight: inFlight, stale: func() bool { return h.ledger.runGen.Load() != gen }}
}

// sessionMade takes the Record just created for the Session's facts, and tells
// the Clients.
func (h *Harness) sessionMade(info record.Info) facts {
	f := h.resetFacts(info.ID, h.factsOfInfo(info))
	h.hub.send(contract.NoticeSessions)
	return f
}

// resetFacts replaces any cached state for a freshly created Record, ensuring
// reusing a deleted Session ID never resurrects prior facts.
// [CONCURRENCY] the facts come last, so whoever reads those of the new Record finds no mark of a Run of the old one.
func (h *Harness) resetFacts(id string, f facts) facts {
	h.settler.unsettle(id)
	h.ledger.forget(id)
	h.sessions.reset(id, f)
	return f
}

// forget drops the cached facts of a deleted Session.
// [CONCURRENCY] a delete served here holds sessionLife, so no Session is made under the ID meanwhile. The watch and a forwarded delete do not, and a forget of theirs that comes after resetFacts drops both the facts and the marks of the Runs of the new Record. The facts go first, so one that resetFacts overtakes takes only the marks.
func (h *Harness) forget(id string) {
	h.settler.unsettle(id)
	h.sessions.delete(id)
	h.ledger.forget(id)
}
