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

	// noted is what was noted here since the last Run, during, was reserved, and
	// wrote what the writes of startWrite that ended since then stored, or may
	// have, by key.
	noted, wrote map[string]string
	during       *inFlight

	// writing is what a write that startWrite began stores, less the keys that
	// something else stored since, and nil without one.
	writing map[string]string
	// touched numbers the last note and the last end of such a write.
	touched uint64
}

// over is what read says of the Session, with what this Instance has yet to
// store. asOf is changesSoFar from before the read, and run what is in flight.
func (held *heldFacts) over(read facts, asOf uint64, run *inFlight) facts {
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
	read = read.with(joined(read.stored, since), held.unstored)
	if run == nil && held.writing == nil && asOf >= held.touched {
		// [DATA-LOSS] a write that failed may have landed, and would be made again over what another Daemon changed since. While one is under way, or a Run starts, the store has not had the last word.
		maps.DeleteFunc(read.unstored, func(key, value string) bool { return value == read.stored[key] })
	}
	return read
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

// enter has noted and wrote begin anew with a Run that was reserved since. Each
// reads the facts before it starts.
func (held *heldFacts) enter(run *inFlight) {
	if run != nil && held.during != run {
		held.noted, held.wrote, held.during = nil, nil, run
	}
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
			read = e.facts.over(read, asOf, e.inFlight)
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
func (b *sessionBook) store(id string, update map[string]string) {
	b.read(id, func(e *sessionEntry) {
		if e.facts != nil {
			b.storeLocked(e.facts, update, nil)
		}
	})
}

// settle records the Run's admission and reports whether a concurrent
// change needs another write, even if the Run has already ended.
func (b *sessionBook) settle(id string, update, waiting map[string]string) (retry bool) {
	b.read(id, func(e *sessionEntry) {
		held := e.facts
		if held == nil {
			return
		}
		b.storeLocked(held, update, waiting)
		held.enter(e.inFlight)
		if again := held.afterAdmission(update); len(again) > 0 {
			held.facts = held.with(held.stored, joined(held.unstored, again))
			retry = true
		}
	})
	return retry
}

// afterAdmission picks the final value of keys written both by the Run's
// start and by a concurrent metadata change.
func (held *heldFacts) afterAdmission(update map[string]string) map[string]string {
	again := map[string]string{}
	for key, value := range update {
		// [CONCURRENCY] a late write can restore an old stop after the Run cleared it.
		if written, ok := held.wrote[key]; ok && written != value {
			again[key] = value
		}
		// [CONCURRENCY] a new stop of this Run takes precedence over its initial clear.
		if noted, ok := held.noted[key]; ok && noted != value {
			again[key] = noted
		}
	}
	return again
}

// storeLocked notes that update is stored now, and that it answers waiting. The
// caller holds mu.
func (b *sessionBook) storeLocked(held *heldFacts, update, waiting map[string]string) {
	left := maps.Clone(held.unstored)
	maps.DeleteFunc(left, func(key, value string) bool {
		now, stored := update[key]
		answered, waited := waiting[key]
		return stored && (value == now || waited && value == answered)
	})
	for key := range update {
		delete(held.writing, key)
	}
	held.facts = held.with(joined(held.stored, update), left)
	b.changes++
	held.number(update, b.changes)
}

// startWrite returns what of the Session is yet to be stored, for a write of it
// that begins and that endWrite ends, or update when nothing is held of it. One
// such write of a Session goes at a time.
func (b *sessionBook) startWrite(id string, update map[string]string) map[string]string {
	b.read(id, func(e *sessionEntry) {
		if held := e.facts; held != nil {
			update = held.unstored
			if len(update) > 0 {
				held.writing = maps.Clone(update)
			}
		}
	})
	return update
}

// endWrite notes that the write of what startWrite returned ended with err.
func (b *sessionBook) endWrite(id string, written map[string]string, err error) {
	b.read(id, func(e *sessionEntry) {
		held := e.facts
		if held == nil {
			return
		}
		now, again := joined(held.stored, held.unstored), map[string]string{}
		for key := range written {
			// [CONCURRENCY] a Run that started meanwhile stored the key too, and either may have come last, so what holds is stored once more: a stop that the Run took back would be there for good.
			if _, last := held.writing[key]; !last && held.writing != nil {
				again[key] = now[key]
			}
		}
		held.writing = nil
		held.enter(e.inFlight)
		held.wrote = joined(held.wrote, written)
		if err == nil {
			b.storeLocked(held, written, nil)
		}
		held.facts = held.with(held.stored, joined(held.unstored, again))
		b.changes++
		held.touched = b.changes
	})
}

// note takes update for so, though no write has stored it yet. What the store has
// already waits for no write, unless another value did, or a Run may take it back
// or have done so. A person's stop is always written.
func (b *sessionBook) note(id string, update map[string]string) {
	b.read(id, func(e *sessionEntry) {
		held := e.facts
		if held == nil {
			return
		}
		left := joined(held.unstored, update)
		for key, value := range update {
			// [CONCURRENCY] the write of the value before may be under way, and would store a stop for good that was taken back meanwhile. A Run that starts may be about to store that the last stop is over, or did so and ended before that is noted here (settle), and the new one would be forgotten.
			_, waited := held.unstored[key]
			takenBack := key == contract.SessionHumanStopped && (e.inFlight != nil || value == metadataTrue)
			if !waited && !takenBack && value == held.stored[key] {
				delete(left, key)
			}
		}
		held.facts = held.with(held.stored, left)
		held.enter(e.inFlight)
		held.noted = joined(held.noted, update)
		b.changes++
		held.touched = b.changes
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
			held.enter(e.inFlight)
			merged = held.over(read, asOf, e.inFlight)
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
// of keepID, those with something yet to be stored or being written, and those of
// a Session with a Run in flight. The caller holds mu.
func (b *sessionBook) pruneLocked(keepID string) {
	for id, entry := range b.entries {
		if b.held <= maxHeldFacts {
			return
		}
		if id == keepID || entry.facts == nil || len(entry.facts.unstored) > 0 || entry.facts.writing != nil || entry.inFlight != nil {
			continue
		}
		b.editLocked(id, func(e *sessionEntry) { e.facts = nil })
	}
}

// owesStop reports whether a person's stop of the Session waits to be stored.
func (b *sessionBook) owesStop(id string) (owed bool) {
	b.read(id, func(e *sessionEntry) {
		owed = e.facts != nil && e.facts.unstored[contract.SessionHumanStopped] == metadataTrue
	})
	return owed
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
