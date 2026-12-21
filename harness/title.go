package harness

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"
)

// errPendingSuperseded signals that a cached pending metadata update was
// superseded by a newer Record generation, remote rename, or newer Run.
var errPendingSuperseded = errors.New("harness: pending metadata superseded")

// pendingUpdate captures cached metadata waiting to be flushed along with the
// Record generation and baseline title it was derived from.
type pendingUpdate struct {
	update    map[string]string
	createdAt time.Time
	baseTitle string
	baseMCP   string
	byPerson  bool
}

func (p pendingUpdate) filterFor(stored facts) map[string]string {
	if !p.createdAt.IsZero() && !stored.createdAt.IsZero() && !stored.createdAt.Equal(p.createdAt) {
		return nil
	}
	out := maps.Clone(p.update)
	if !p.keepTitleFor(stored) {
		delete(out, contract.SessionTitle)
		delete(out, contract.SessionTitleBy)
	}
	if stored.rawMCP != p.baseMCP {
		delete(out, contract.SessionMCPTools)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func (p pendingUpdate) keepTitleFor(stored facts) bool {
	title, has := p.update[contract.SessionTitle]
	if !has {
		return false
	}
	if p.byPerson {
		return !stored.byPerson || stored.title == p.baseTitle || stored.title == title
	}
	if stored.byPerson {
		return false
	}
	return stored.title == "" || stored.title == p.baseTitle
}

// storeTitle writes a pending title into the Session's metadata, including
// during a Run. A refused write leaves the title pending for another attempt.
func (h *Harness) storeTitle(id string) {
	unlock := h.titleLocks.lock(id)
	defer unlock()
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
	var errs []error
	for id, pending := range h.pendingTitles() {
		errs = append(errs, h.storeOneTitleLeft(ctx, id, pending))
	}
	return errors.Join(errs...)
}

func (h *Harness) pendingTitles() map[string]pendingUpdate {
	h.mu.Lock()
	defer h.mu.Unlock()
	left := map[string]pendingUpdate{}
	for id, f := range h.sessions {
		if update := f.pendingMetadata(); update != nil {
			left[id] = pendingUpdate{
				update:    update,
				createdAt: f.createdAt,
				baseTitle: f.title,
				baseMCP:   f.rawMCP,
				byPerson:  f.byPerson,
			}
		}
	}
	return left
}

func (h *Harness) storeOneTitleLeft(ctx context.Context, id string, pending pendingUpdate) error {
	unlock := h.titleLocks.lock(id)
	defer unlock()
	// [WORKAROUND] a draining Runner refuses metadata writes; remove this once it can save pending titles during shutdown.
	var filtered map[string]string
	check := func(rec *record.Record) error {
		info := rec.Info()
		filtered = pending.filterFor(factsOfInfo(info))
		if len(filtered) == 0 {
			return errPendingSuperseded
		}
		return nil
	}
	err := h.takeOverBounded(ctx, id, check, func(rec *record.Record) {
		for _, key := range slices.Sorted(maps.Keys(filtered)) {
			rec.Set(key, filtered[key])
		}
	})
	if err == nil {
		h.stored(id, filtered)
		return nil
	}
	if errors.Is(err, errHolderAlive) || errors.Is(err, errPendingSuperseded) || isNotFound(err) {
		return nil
	}
	return err
}

// writeMetadata writes a title through the Runner, even if the watch was
// canceled, while bounding the store write by persistTimeout.
func (h *Harness) writeMetadata(id string, update map[string]string) error {
	ctx, cancel := detachedPersistContext(h.ctx)
	defer cancel()
	if err := h.runner.SetMetadata(ctx, id, update); err != nil {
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
		f.rawMCP = raw
	}
	title, hasTitle := wrote[contract.SessionTitle]
	// [DATA-LOSS] a write of the Agent's title that ends after the person renamed to the same title leaves the person's to store, with who gave it.
	if !hasTitle || f.reported != title || f.byPerson && wrote[contract.SessionTitleBy] != contract.TitleByPerson {
		return
	}
	f.title, f.reported = title, ""
}

// retitled notes the title a settling stored, and tells the Clients.
func (h *Harness) retitled(id, title string) {
	h.mu.Lock()
	if f, ok := h.sessions[id]; ok {
		f.title = title
		if !f.byPerson && f.reported == title {
			f.reported = ""
		}
	}
	h.mu.Unlock()
	h.hub.send(contract.NoticeSessions)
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
	unlock := h.titleLocks.lock(id)
	defer unlock()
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

// mergeMode distinguishes merging cached facts while this Instance owns an
// active Run/admission on the Session versus an idle read.
type mergeMode uint8

const (
	mergeIdle mergeMode = iota
	mergeActive
)

func (h *Harness) mergeModeLocked(id string) mergeMode {
	if _, running := h.running[id]; running {
		return mergeActive
	}
	if _, admitted := h.admissions[id]; admitted {
		return mergeActive
	}
	return mergeIdle
}

// viewFacts overlays any pending local title/state onto stored facts for
// read-only presentation (list, search, get) without mutating h.sessions.
func (h *Harness) viewFacts(id string, stored facts) facts {
	h.mu.Lock()
	defer h.mu.Unlock()
	if old, ok := h.sessions[id]; ok && sameRecordGeneration(*old, stored) {
		return mergeFacts(*old, stored, h.mergeModeLocked(id))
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
			f = mergeFacts(*old, f, h.mergeModeLocked(id))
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

func mergeFacts(old, next facts, mode mergeMode) facts {
	if keepPendingTitle(old, next) {
		next.reported = old.reported
	}
	next.byPerson = next.byPerson || old.byPerson
	next.ran = next.ran || old.ran
	if next.epoch == "" {
		next.epoch = old.epoch
	}
	if old.frozenMCPDirty || (old.mcpFrozen && !next.mcpInStore) {
		next.frozenMCP = slices.Clone(old.frozenMCP)
		next.rawMCP = old.rawMCP
		next.mcpFrozen = old.mcpFrozen
		next.mcpInStore = old.mcpInStore
		next.frozenMCPDirty = old.frozenMCPDirty
	} else if mode == mergeActive && !old.mcpFrozen && !next.mcpInStore {
		// [CONCURRENCY] never let a concurrent reread clobber pending Turn 1 MCP discovery on this Instance.
		next.mcpFrozen = false
		next.frozenMCP = nil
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
	if old.epoch != "" && next.epoch != "" && old.epoch != next.epoch {
		return false
	}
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

// seeTitle reads a reply or a Tool Result of the watch for a title the Agent
// reported, and reports it.
func (h *Harness) seeTitle(id string, message models.Message) {
	if h.titles == nil {
		h.titles = map[string]titleCalls{}
	}
	if h.titles[id] == nil {
		h.titles[id] = titleCalls{}
	}
	if title, ok := h.titles[id].see(message); ok {
		h.report(id, title)
	}
}

// titleCalls holds, by call, the titles the update_session calls of one
// Session name, until each call's result says whether the tool accepted it.
type titleCalls map[models.ToolCallID]string

// see reads one Message of the Session, a reply or a Tool Result, in order,
// and returns the title of an update_session call once its result says the
// tool accepted it.
func (c titleCalls) see(message models.Message) (string, bool) {
	for _, call := range message.ToolCalls {
		if call.ToolID != contract.ToolUpdateSession {
			continue
		}
		var update contract.SessionUpdate
		if json.Unmarshal(call.Arguments, &update) == nil && update.Title != "" {
			c[call.ID] = update.Title
		}
	}
	result := message.ToolResult
	if result == nil {
		return "", false
	}
	title, ok := c[result.CallID]
	delete(c, result.CallID)
	// [CONTRACT] a title is taken only once update_session accepted the report.
	return title, ok && result.Status == models.ToolResultStatusOK
}

// titleBehind returns the last title the Agent reported in the Messages of doc,
// when doc stores another and the person gave none.
func titleBehind(doc record.Document) (string, bool) {
	if doc.Metadata[contract.SessionTitleBy] == contract.TitleByPerson {
		return "", false
	}
	calls, last := titleCalls{}, ""
	for _, message := range doc.Messages {
		if title, ok := calls.see(message); ok {
			last = title
		}
	}
	return last, last != "" && last != doc.Metadata[contract.SessionTitle]
}

// report shows and schedules a write of the Agent's title, unless the person
// gave the title.
func (h *Harness) report(id, title string) {
	h.mu.Lock()
	f, ok := h.sessions[id]
	ok = ok && !f.byPerson
	if ok {
		f.reported = title
	}
	h.mu.Unlock()
	if ok {
		h.hub.send(contract.NoticeSessions)
		// [LIVENESS] the watch keeps reading while the title waits for the Writer.
		h.letters.Go(func() { h.storeTitle(id) })
	}
}
