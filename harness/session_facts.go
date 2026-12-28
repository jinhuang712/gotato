package harness

import (
	"cmp"
	"context"
	"fmt"
	"maps"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/postoffice"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"
)

// maxHeldFacts bounds how many Sessions have their facts kept in memory.
const maxHeldFacts = 4096

// heldFacts are the facts of one Session, as this Instance read or changed them.
type heldFacts struct {
	facts

	// changed has the number of the last change made here to each key of stored
	// that had one. A key without is as the last read had it, which another
	// Daemon may have changed since.
	changed map[string]uint64

	// noted is what was noted here since the Run during was reserved, by key.
	noted  map[string]string
	during *inFlight
}

// over is what read says of the Session, with what this Instance has yet to
// store. asOf is changesSoFar from before the read.
func (held *heldFacts) over(read facts, asOf uint64) facts {
	if !sameRecord(held.facts, read) {
		return read
	}
	since := map[string]string{}
	for key, number := range held.changed {
		// [CONCURRENCY] the read may have begun before the change and does not take it back: a helper would report twice, or wake the parent it was detached from.
		if number > asOf {
			since[key] = held.stored[key]
		}
	}
	read.ran = read.ran || held.ran
	read.epoch = cmp.Or(read.epoch, held.epoch)
	return read.with(joined(read.stored, since), held.unstored)
}

// number notes that the change of that number made here gave the keys of update.
func (held *heldFacts) number(update map[string]string, change uint64) {
	if held.changed == nil {
		held.changed = make(map[string]uint64, len(update))
	}
	for key := range update {
		held.changed[key] = change
	}
}

// notedIn is what was noted here since run was reserved, and nothing without a
// run.
func (held *heldFacts) notedIn(run *inFlight) map[string]string {
	if run == nil || held.during != run {
		return nil
	}
	return held.noted
}

// factsOf returns a copy of the facts held of a Session.
// [CONCURRENCY] the copy is taken under mu, since a launch writes the facts while a tool of its Run reads them. The slice and the map in it are shared, and nobody writes in them.
func (b *sessionBook) factsOf(id string) (f facts, ok bool) {
	b.read(id, func(e *sessionEntry) {
		if ok = e.facts != nil; ok {
			f = e.facts.facts
		}
	})
	return f, ok
}

// view lays what this Instance changed over facts read from the store, for
// something shown, and holds nothing of them. asOf is changesSoFar from before
// the read.
func (b *sessionBook) view(id string, read facts, asOf uint64) facts {
	b.read(id, func(e *sessionEntry) {
		if e.facts != nil {
			read = e.facts.over(read, asOf)
		}
	})
	return read
}

// changeFacts changes what is held of a Session, other than what the store has,
// with change, and does nothing for a Session of which nothing is held.
// [CONCURRENCY] change runs under mu: it takes no lock, reads and writes no store, and keeps no pointer to the facts.
func (b *sessionBook) changeFacts(id string, change func(*facts)) {
	b.read(id, func(e *sessionEntry) {
		if e.facts != nil {
			change(&e.facts.facts)
		}
	})
}

// store notes that update is stored now.
func (b *sessionBook) store(id string, update map[string]string) { b.settle(id, update, nil) }

// settle notes that update is stored now and answers waiting, what was yet to
// be stored as update was made. What a key was given since then still waits, and
// so does what it was given during the Run in flight, whose start may store
// update after that.
func (b *sessionBook) settle(id string, update, waiting map[string]string) {
	b.read(id, func(e *sessionEntry) {
		held := e.facts
		if held == nil {
			return
		}
		left := maps.Clone(held.unstored)
		maps.DeleteFunc(left, func(key, value string) bool {
			now, stored := update[key]
			answered, waited := waiting[key]
			return stored && (value == now || waited && value == answered)
		})
		for key, value := range held.notedIn(e.inFlight) {
			// [CONCURRENCY] the Run that takes a stop back is noted once it started, and a stop of that Run may have come before: a report would wake the Session it stopped.
			if now, stored := update[key]; stored && now != value {
				left = joined(left, map[string]string{key: value})
			}
		}
		held.facts = held.with(joined(held.stored, update), left)
		b.changes++
		held.number(update, b.changes)
	})
}

// note takes update for so, though no write has stored it yet. What the store has
// already waits for no write, unless another value did.
func (b *sessionBook) note(id string, update map[string]string) {
	b.read(id, func(e *sessionEntry) {
		held := e.facts
		if held == nil {
			return
		}
		left := joined(held.unstored, update)
		for key, value := range update {
			// [CONCURRENCY] the write of the value before may be under way, and would store a stop for good that was taken back meanwhile.
			if _, waited := held.unstored[key]; !waited && value == held.stored[key] {
				delete(left, key)
			}
		}
		held.facts = held.with(held.stored, left)
		held.noted, held.during = joined(held.notedIn(e.inFlight), update), e.inFlight
	})
}

// remember holds the facts read from the store under what this Instance changed
// since asOf, the changesSoFar from before the read, or has yet to store of the
// same Record. A read of an older Record takes the place of none.
func (b *sessionBook) remember(id string, read facts, asOf uint64) (merged facts) {
	b.mu.Lock()
	defer b.mu.Unlock()
	merged = read
	b.editLocked(id, func(e *sessionEntry) {
		held := e.facts
		switch {
		case held == nil:
			e.facts = &heldFacts{facts: read}
		case !isOlderRecord(read, held.facts):
			merged = held.over(read, asOf)
			// [CONCURRENCY] a read that began before a change made here is still to come, so the change keeps its number.
			held.facts = merged
		}
	})
	b.pruneLocked(id)
	return merged
}

// changesSoFar is the number of the last change made here to any facts, for a
// read of the store that begins.
func (b *sessionBook) changesSoFar() uint64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.changes
}

// pruneLocked drops facts until no more than maxHeldFacts are held. It keeps those
// of keepID, those with something yet to be stored, and those of a Session with a
// Run in flight. The caller holds mu.
func (b *sessionBook) pruneLocked(keepID string) {
	for id, entry := range b.entries {
		if b.held <= maxHeldFacts {
			return
		}
		if id == keepID || entry.facts == nil || len(entry.facts.unstored) > 0 || entry.inFlight != nil {
			continue
		}
		b.editLocked(id, func(e *sessionEntry) { e.facts = nil })
	}
}

// unstored returns, by Session, the facts that no write has stored whole.
func (b *sessionBook) unstored() map[string]facts {
	b.mu.Lock()
	defer b.mu.Unlock()
	left := map[string]facts{}
	for id, entry := range b.entries {
		if entry.facts != nil && len(entry.facts.unstored) > 0 {
			left[id] = entry.facts.facts
		}
	}
	return left
}

// facts returns the facts of a Session, from the cache or the store. Another
// Daemon may have changed the Session since they were read.
func (h *Harness) facts(ctx context.Context, id string) (facts, error) {
	if f, ok := h.sessions.factsOf(id); ok {
		return f, nil
	}
	return h.readFacts(ctx, id)
}

// factsNow returns the facts of a Session as they are, for a change that goes by
// them: from the store when another Daemon may write there, unless a Run in
// flight here keeps the others out.
func (h *Harness) factsNow(ctx context.Context, id string) (facts, error) {
	if (h.shared || h.cfg.DataDir != "") && !h.isAdmitted(id) {
		return h.readFacts(ctx, id)
	}
	return h.facts(ctx, id)
}

// readFacts reads the facts of a Session from the store, and remembers them.
func (h *Harness) readFacts(ctx context.Context, id string) (facts, error) {
	asOf := h.sessions.changesSoFar()
	rec, err := h.openRecord(ctx, id)
	if err != nil {
		return facts{}, fmt.Errorf("harness: read session %s: %w", id, err)
	}
	return h.sessions.remember(id, h.factsOfRecord(rec), asOf), nil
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
		if waiting.Message.Notice.Kind == postoffice.LetterRunStopped {
			return ""
		}
	}
	return runs[len(runs)-1].RunID
}

// sessionMade takes the Record just created for the Session's facts, and tells
// the Clients.
func (h *Harness) sessionMade(info record.Info) facts {
	f := h.factsOfInfo(info)
	h.sessions.reset(info.ID, f)
	h.hub.send(contract.NoticeSessions)
	return f
}
