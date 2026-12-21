package harness

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"
)

// storeTitle writes a pending title into the Session's metadata, including
// during a Run. A refused write leaves the title pending for another attempt.
func (h *Harness) storeTitle(id string) {
	h.titleMu.Lock()
	defer h.titleMu.Unlock()
	h.mu.Lock()
	f, ok := h.sessions[id]
	var update map[string]string
	if ok {
		update = f.pendingMetadata()
	}
	h.mu.Unlock()
	if update == nil {
		return
	}
	if h.writeMetadata(id, update) != nil {
		return
	}
	h.stored(id, update)
}

// storeTitlesLeft writes the titles that wait into the store, once the Runner
// is closed and holds no Session.
func (h *Harness) storeTitlesLeft(ctx context.Context) error {
	h.titleMu.Lock()
	defer h.titleMu.Unlock()
	var errs []error
	for id, update := range h.pendingTitles() {
		errs = append(errs, h.storeOneTitleLeft(ctx, id, update))
	}
	return errors.Join(errs...)
}

func (h *Harness) pendingTitles() map[string]map[string]string {
	h.mu.Lock()
	defer h.mu.Unlock()
	left := map[string]map[string]string{}
	for id, f := range h.sessions {
		if update := f.pendingMetadata(); update != nil {
			left[id] = update
		}
	}
	return left
}

func (h *Harness) storeOneTitleLeft(ctx context.Context, id string, update map[string]string) error {
	// [WORKAROUND] a draining Runner refuses metadata writes; remove this once it can save pending titles during shutdown.
	err := h.takeOver(ctx, id, nil, func(rec *record.Record) {
		for _, key := range slices.Sorted(maps.Keys(update)) {
			rec.Set(key, update[key])
		}
	})
	if err == nil {
		h.stored(id, update)
		return nil
	}
	if errors.Is(err, errHolderAlive) || isNotFound(err) {
		return nil
	}
	return err
}

// writeMetadata writes a title through the Runner, even if the watch was canceled.
func (h *Harness) writeMetadata(id string, update map[string]string) error {
	if err := h.runner.SetMetadata(context.WithoutCancel(h.ctx), id, update); err != nil {
		return fmt.Errorf("harness: write the title of session %s: %w", id, err)
	}
	return nil
}

// stored notes that the title and frozen MCP specs of wrote are stored.
func (h *Harness) stored(id string, wrote map[string]string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	f, ok := h.sessions[id]
	if !ok {
		return
	}
	if raw, has := wrote[contract.SessionMCPTools]; has && marshalFrozenMCP(f.frozenMCP) == raw {
		f.frozenMCPDirty = false
		f.mcpInStore = true
	}
	title, hasTitle := wrote[contract.SessionTitle]
	// [DATA-LOSS] a write of the Agent's title that ends after the person renamed to the same title leaves the person's to store, with who gave it.
	if !hasTitle || f.reported != title || f.byPerson && wrote[contract.SessionTitleBy] != contract.TitleByPerson {
		return
	}
	f.title, f.reported = title, ""
}

// rename answers POST RouteTitle: it shows and stores the person's title,
// including during a Run.
func (h *Harness) rename(w http.ResponseWriter, r *http.Request) {
	var request contract.Rename
	if !decode(w, r, &request) {
		return
	}
	id, title := r.PathValue("id"), strings.TrimSpace(request.Title)
	if title == "" {
		writeError(w, models.ErrorOf(models.CodeInvalidArgument, "harness: the title is blank"))
		return
	}
	h.settle(r.Context(), id)
	if _, err := h.factsForMutation(r.Context(), id); err != nil {
		writeError(w, err)
		return
	}
	if err := h.applyPersonTitle(id, title); err != nil {
		writeError(w, err)
		return
	}
	h.hub.send(contract.NoticeSessions)
	w.WriteHeader(http.StatusNoContent)
}

func (h *Harness) applyPersonTitle(id, title string) error {
	h.titleMu.Lock()
	defer h.titleMu.Unlock()
	update := map[string]string{
		contract.SessionTitle:   title,
		contract.SessionTitleBy: contract.TitleByPerson,
	}
	if err := h.writeMetadata(id, update); err != nil {
		return err
	}
	h.mu.Lock()
	if f, ok := h.sessions[id]; ok {
		f.byPerson, f.title, f.reported = true, title, ""
	}
	h.mu.Unlock()
	return nil
}

func (f facts) pendingMetadata() map[string]string {
	var update map[string]string
	if f.reported != "" {
		update = f.titleMetadata(f.reported)
	}
	if f.frozenMCPDirty {
		if update == nil {
			update = map[string]string{}
		}
		update[contract.SessionMCPTools] = marshalFrozenMCP(f.frozenMCP)
	}
	return update
}

// titleMetadata is the metadata that stores title: with who gave it, when
// the person did.
func (f facts) titleMetadata(title string) map[string]string {
	update := map[string]string{contract.SessionTitle: title}
	if f.byPerson {
		update[contract.SessionTitleBy] = contract.TitleByPerson
	}
	return update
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
		if id == keepID || f.reported != "" || f.frozenMCPDirty {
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

func mergeFacts(old, next facts) facts {
	if keepPendingTitle(old, next) {
		next.reported = old.reported
	}
	next.byPerson = next.byPerson || old.byPerson
	next.ran = next.ran || old.ran
	if old.frozenMCPDirty || (old.mcpFrozen && !next.mcpInStore) {
		next.frozenMCP = slices.Clone(old.frozenMCP)
		next.mcpFrozen = old.mcpFrozen
		next.mcpInStore = old.mcpInStore
		next.frozenMCPDirty = old.frozenMCPDirty
	}
	return next
}

func keepPendingTitle(old, next facts) bool {
	if old.reported == "" {
		return false
	}
	if next.title == old.reported && (!old.byPerson || next.byPerson) {
		return false
	}
	return !next.byPerson || next.title == old.title
}

func sameRecordGeneration(old, next facts) bool {
	if !old.createdAt.IsZero() && !next.createdAt.IsZero() && !old.createdAt.Equal(next.createdAt) {
		return false
	}
	return next.runs >= old.runs
}

// resetFacts replaces any cached state for a freshly created Record, ensuring
// reusing a deleted Session ID never resurrects prior facts.
func (h *Harness) resetFacts(id string, f facts) facts {
	h.unsettle(id)
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.lastEnded, id)
	delete(h.stops, id)
	delete(h.closed, id)
	h.sessions[id] = &f
	return f
}
