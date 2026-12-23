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

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"
)

// errSuperseded signals that what waited to be stored of a Session is not to be,
// since its Record was made anew, or somebody else gave the title.
var errSuperseded = errors.New("harness: pending metadata superseded")

// change writes update into the metadata of the Session, and into its facts once
// it is stored.
func (h *Harness) change(id string, update map[string]string) error {
	if err := h.writeMetadata(id, update); err != nil {
		return err
	}
	h.sessions.store(id, h.withNamedWorkspace(update))
	return nil
}

// keep takes update for so at once, and stores it. A write that fails leaves it
// to the next one, or to the end of this Harness.
func (h *Harness) keep(id string, update map[string]string) {
	h.sessions.note(id, update)
	defer h.storing.lock(id)()
	if f, held := h.sessions.get(id); held {
		update = f.unstored
	}
	if len(update) > 0 {
		_ = h.change(id, update)
	}
}

// storeAllLeft writes what waits to be stored of every Session, once the Runner
// is closed and holds none.
func (h *Harness) storeAllLeft(ctx context.Context) error {
	var errs []error
	for id, f := range h.sessions.unstored() {
		errs = append(errs, h.storeLeft(ctx, id, f))
	}
	return errors.Join(errs...)
}

func (h *Harness) storeLeft(ctx context.Context, id string, f facts) error {
	defer h.storing.lock(id)()
	// [WORKAROUND] a draining Runner refuses metadata writes; remove this once it can save pending titles during shutdown.
	var left map[string]string
	check := func(rec *record.Record) error {
		if left = f.leftFor(h.factsOfInfo(rec.Info())); len(left) == 0 {
			return errSuperseded
		}
		return nil
	}
	err := h.takeOverBounded(ctx, id, check, func(rec *record.Record) {
		for _, key := range slices.Sorted(maps.Keys(left)) {
			rec.Set(key, left[key])
		}
	})
	if err == nil {
		h.sessions.store(id, left)
		return nil
	}
	if errors.Is(err, errHolderAlive) || errors.Is(err, errSuperseded) || isNotFound(err) {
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
	if _, err := h.factsNow(r.Context(), id); err != nil {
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
	defer h.storing.lock(id)()
	return h.change(id, map[string]string{
		contract.SessionTitle:   title,
		contract.SessionTitleBy: contract.TitleByPerson,
	})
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
		h.titleReported(id, title)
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

// titleReported shows and schedules a write of the Agent's title, unless the person
// gave the title.
func (h *Harness) titleReported(id, title string) {
	f, held := h.sessions.get(id)
	if !held || f.byPerson {
		return
	}
	h.sessions.note(id, map[string]string{contract.SessionTitle: title})
	h.hub.send(contract.NoticeSessions)
	// [LIVENESS] the watch keeps reading while the title waits for the Writer.
	h.letters.Go(func() { h.keep(id, nil) })
}
