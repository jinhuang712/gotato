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
	f, _ := h.sessions.get(id)
	update := f.pendingMetadata()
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
	for id, pending := range h.sessions.pendingTitles() {
		errs = append(errs, h.storeOneTitleLeft(ctx, id, pending))
	}
	return errors.Join(errs...)
}

func (h *Harness) storeOneTitleLeft(ctx context.Context, id string, pending pendingUpdate) error {
	unlock := h.titleLocks.lock(id)
	defer unlock()
	// [WORKAROUND] a draining Runner refuses metadata writes; remove this once it can save pending titles during shutdown.
	var filtered map[string]string
	check := func(rec *record.Record) error {
		info := rec.Info()
		filtered = pending.filterFor(h.factsOfInfo(info))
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

// writeMetadata writes metadata through the Runner, even if the watch was
// canceled, while bounding the store write by persistTimeout.
func (h *Harness) writeMetadata(id string, update map[string]string) error {
	ctx, cancel := detachedPersistContext(h.ctx)
	defer cancel()
	if err := h.runner.SetMetadata(ctx, id, update); err != nil {
		return fmt.Errorf("harness: write the metadata of session %s: %w", id, err)
	}
	return nil
}

// stored notes that the title of wrote is stored.
func (h *Harness) stored(id string, wrote map[string]string) {
	title, hasTitle := wrote[contract.SessionTitle]
	h.sessions.update(id, func(f *facts) {
		// [DATA-LOSS] a write of the Agent's title that ends after the person renamed to the same title leaves the person's to store, with who gave it.
		if !hasTitle || f.reported != title || f.byPerson && wrote[contract.SessionTitleBy] != contract.TitleByPerson {
			return
		}
		f.title, f.reported = title, ""
	})
}

// retitled notes the title a settling stored, and tells the Clients.
func (h *Harness) retitled(id, title string) {
	h.sessions.update(id, func(f *facts) {
		f.title = title
		if !f.byPerson && f.reported == title {
			f.reported = ""
		}
	})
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
	h.sessions.update(id, func(f *facts) { f.byPerson, f.title, f.reported = true, title, "" })
	return nil
}

func (f facts) pendingMetadata() map[string]string {
	if f.reported == "" {
		return nil
	}
	return f.titleMetadata(f.reported)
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
	shown := false
	h.sessions.update(id, func(f *facts) {
		if !f.byPerson {
			f.reported, shown = title, true
		}
	})
	if shown {
		h.hub.send(contract.NoticeSessions)
		// [LIVENESS] the watch keeps reading while the title waits for the Writer.
		h.letters.Go(func() { h.storeTitle(id) })
	}
}
