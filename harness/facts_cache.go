package harness

import (
	"context"
	"fmt"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/postoffice"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"
)

// maxCachedSessions bounds clean, idle entries retained in h.sessions.
const maxCachedSessions = 4096

// cached returns a copy of the facts the cache holds of a Session.
// [CONCURRENCY] the copy is taken under mu, since a launch writes the facts while a tool of its Run reads them.
func (h *Harness) cached(id string) (f facts, ok bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	held, ok := h.sessions[id]
	if !ok {
		return facts{}, false
	}
	return *held, true
}

// facts returns the facts of a Session, from the cache or the store.
func (h *Harness) facts(ctx context.Context, id string) (facts, error) {
	if f, ok := h.cached(id); ok {
		return f, nil
	}
	return h.refreshFacts(ctx, id)
}

// factsForMutation returns fresh facts from the store when this Instance does
// not hold an active Run on id and another Daemon may share the store or
// DataDir, preventing stale cache entries from overwriting peer mutations.
func (h *Harness) factsForMutation(ctx context.Context, id string) (facts, error) {
	if (h.multiInstance() || h.cfg.DataDir != "") && !h.isRunning(id) {
		return h.refreshFacts(ctx, id)
	}
	return h.facts(ctx, id)
}

// refreshFacts reads a Session's current facts from the store and updates the
// cache, so multi-instance mutations are never overwritten by stale memory.
func (h *Harness) refreshFacts(ctx context.Context, id string) (facts, error) {
	doc, err := h.runner.Record(ctx, id)
	if err != nil {
		return facts{}, fmt.Errorf("harness: read session %s: %w", id, err)
	}
	return h.remember(id, factsOfDoc(doc)), nil
}

// reread reads the facts of a Session from the store again before a Run:
// another Daemon may have run it since, on another model or under other rules.
func (h *Harness) reread(ctx context.Context, id string) (facts, error) {
	rec, err := h.openRecord(ctx, id)
	if err != nil {
		return facts{}, fmt.Errorf("harness: read session %s: %w", id, err)
	}
	return h.remember(id, factsOfRecord(rec)), nil
}

// factsOfRecord reads the facts of a Session a Run is about to start in.
func factsOfRecord(rec *record.Record) facts {
	f := factsOfInfo(rec.Info())
	f.epoch = rec.RecordEpoch()
	f.stopped = lostStop(rec)
	f.segment = rec.NextSegment() - 1
	return f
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
		if waiting.Kind == postoffice.NoticeRunStopped {
			return ""
		}
	}
	return runs[len(runs)-1].RunID
}

// viewFacts overlays any pending local title/state onto stored facts for
// read-only presentation (list, search, get) without mutating h.sessions.
func (h *Harness) viewFacts(id string, stored facts) facts {
	h.mu.Lock()
	defer h.mu.Unlock()
	if old, ok := h.sessions[id]; ok && sameRecordGeneration(*old, stored) {
		return mergeFacts(*old, stored)
	}
	return stored
}

// remember caches the facts read from the store, keeping pending local state
// only for the same Record generation and never overwriting a newer Record
// with a stale read.
func (h *Harness) remember(id string, f facts) facts {
	h.mu.Lock()
	defer h.mu.Unlock()
	if old, ok := h.sessions[id]; ok {
		if !old.createdAt.IsZero() && !f.createdAt.IsZero() && f.createdAt.Before(old.createdAt) {
			return f
		}
		if sameRecordGeneration(*old, f) {
			f = mergeFacts(*old, f)
		}
	}
	h.sessions[id] = &f
	h.pruneSessionsLocked(id)
	return f
}

func (h *Harness) pruneSessionsLocked(keepID string) {
	if len(h.sessions) <= maxCachedSessions {
		return
	}
	for id, f := range h.sessions {
		if len(h.sessions) <= maxCachedSessions {
			return
		}
		if id == keepID || f.reported != "" {
			continue
		}
		if _, running := h.running[id]; running {
			continue
		}
		if _, admitted := h.admissions[id]; admitted {
			continue
		}
		delete(h.sessions, id)
	}
}

// resetFacts replaces any cached state for a freshly created Record, ensuring
// reusing a deleted Session ID never resurrects prior facts.
func (h *Harness) resetFacts(id string, f facts) facts {
	h.settler.unsettle(id)
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.lastEnded, id)
	delete(h.stops, id)
	delete(h.closed, id)
	h.sessions[id] = &f
	return f
}

// forget drops the cached facts of a deleted Session.
func (h *Harness) forget(id string) {
	h.settler.unsettle(id)
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.sessions, id)
	delete(h.lastEnded, id)
	delete(h.stops, id)
	delete(h.closed, id)
}
