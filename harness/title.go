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
	h.mu.Lock()
	left := map[string]map[string]string{}
	for id, f := range h.sessions {
		if update := f.pendingMetadata(); update != nil {
			left[id] = update
		}
	}
	h.mu.Unlock()
	var errs []error
	for id, update := range left {
		// [WORKAROUND] a draining Runner refuses metadata writes; remove this once it can save pending titles during shutdown.
		err := h.takeOver(ctx, id, func(rec *record.Record) {
			for _, key := range slices.Sorted(maps.Keys(update)) {
				rec.Set(key, update[key])
			}
		})
		if err == nil {
			h.stored(id, update)
		}
		errs = append(errs, err)
	}
	return errors.Join(errs...)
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
	f, err := h.factsForMutation(r.Context(), id)
	if err != nil {
		writeError(w, err)
		return
	}
	f.byPerson, f.reported = true, title
	h.mu.Lock()
	h.sessions[id] = &f
	h.mu.Unlock()
	h.storeTitle(id)
	h.hub.send(contract.NoticeSessions)
	w.WriteHeader(http.StatusNoContent)
}
