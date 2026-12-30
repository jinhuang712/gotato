package harness

import (
	"context"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/timeline"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/record"
)

// helperRead is what the stored Sessions of helpers say they used, by Session,
// so that one is read again only once it changed.
type helperRead struct {
	mu       sync.Mutex
	sessions map[string]helperWork
}

// helperWork is the requests of a helper as it was updated last, and how long its
// Runs that ended took together.
type helperWork struct {
	updated  time.Time
	requests []helperRequest
	worked   time.Duration
}

// helperRequest is what one request of a helper used, and the model it went to.
type helperRequest struct {
	model string
	usage models.Usage
}

// helpers answers GET RouteHelpers.
func (h *Harness) helpers(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	h.look(r.Context())
	if _, err := h.openRecord(r.Context(), id); err != nil {
		WriteError(w, err)
		return
	}
	look := h.newSessionLook()
	infos, err := h.helpersUnder(r.Context(), id)
	if err != nil {
		WriteError(w, err)
		return
	}
	list := contract.HelperList{Helpers: make([]contract.Helper, 0, len(infos))}
	rates := h.ratesByModel()
	for _, info := range infos {
		work, err := h.helperWorkOf(r.Context(), info)
		if isNotFound(err) {
			continue
		}
		if err != nil {
			WriteError(w, err)
			return
		}
		list.Helpers = append(list.Helpers, contract.Helper{
			SessionInfo: h.sessionInfo(r.Context(), info, look),
			Usage:       usageByModel(work.requests, rates),
			WorkedMS:    work.worked.Milliseconds(),
		})
	}
	WriteJSON(w, http.StatusOK, list)
}

// helpersUnder lists the helpers a Session spawned and those they spawned, the
// oldest first. A detached Session is a conversation of its own, so neither it
// nor what it spawned is among them.
func (h *Harness) helpersUnder(ctx context.Context, id string) ([]record.Info, error) {
	children := map[string][]record.Info{}
	for info, err := range h.allSessions(ctx) {
		if err != nil {
			return nil, err
		}
		helper := readMetadata(info.Metadata)
		if helper.parent == "" {
			continue
		}
		// One that comes twice counts as it was the last time, and may have been detached since.
		siblings := slices.DeleteFunc(children[helper.parent], func(known record.Info) bool { return known.ID == info.ID })
		if helper.isHelper() {
			siblings = append(siblings, info)
		}
		children[helper.parent] = siblings
	}
	var found []record.Info
	for next := []string{id}; len(next) > 0; next = next[1:] {
		for _, info := range children[next[0]] {
			found = append(found, info)
			next = append(next, info.ID)
		}
		// [LIVENESS] each Session is followed once, so a loop in stored metadata ends.
		delete(children, next[0])
	}
	slices.SortStableFunc(found, func(a, b record.Info) int { return a.CreatedAt.Compare(b.CreatedAt) })
	return found, nil
}

// helperReadMost bounds how many helpers are kept as read.
const helperReadMost = 2000

// helperWorkOf is what a helper used and how long it worked, read again only once the
// helper changed.
func (h *Harness) helperWorkOf(ctx context.Context, info record.Info) (helperWork, error) {
	h.helped.mu.Lock()
	defer h.helped.mu.Unlock()
	if work, ok := h.helped.sessions[info.ID]; ok && work.updated.Equal(info.UpdatedAt) {
		return work, nil
	}
	events, err := h.runner.Events(ctx, info.ID)
	if err != nil {
		return helperWork{}, err
	}
	work := readWork(events)
	work.updated = info.UpdatedAt
	if h.helped.sessions == nil || len(h.helped.sessions) >= helperReadMost {
		// [LIVENESS] what was read is dropped at a bound, so a long-lived Daemon does not keep every helper it ever showed.
		h.helped.sessions = map[string]helperWork{}
	}
	h.helped.sessions[info.ID] = work
	return work, nil
}

// readWork folds a helper's Events into its requests, a compaction's too, and the
// time of its Runs.
func readWork(events []core.Event) helperWork {
	state := timeline.New()
	var out helperWork
	for _, event := range events {
		state.Apply(event)
		if _, ended := event.(core.RunEnded); ended {
			run := state.Run()
			out.worked += run.EndedAt.Sub(run.StartedAt)
		}
	}
	for _, request := range state.Requests() {
		if request.Usage != (models.Usage{}) {
			out.requests = append(out.requests, helperRequest{model: request.ModelID(), usage: request.Usage})
		}
	}
	return out
}

// ratesByModel is what each offered model with known prices costs.
func (h *Harness) ratesByModel() map[string]contract.Rates {
	rates := map[string]contract.Rates{}
	for _, model := range h.setup().Models {
		if model.Rates != nil {
			rates[model.ID] = *model.Rates
		}
	}
	return rates
}

// usageByModel sums requests by the model they went to, in the order the
// models were first used. Each request is priced alone, since its price can
// depend on its size.
func usageByModel(requests []helperRequest, rates map[string]contract.Rates) []contract.ModelUsage {
	var out []contract.ModelUsage
	for _, request := range requests {
		at := slices.IndexFunc(out, func(u contract.ModelUsage) bool { return u.Model == request.model })
		if at < 0 {
			at = len(out)
			out = append(out, contract.ModelUsage{Model: request.model})
		}
		sum := &out[at]
		sum.Requests++
		sum.InputTokens += request.usage.InputTokens
		sum.OutputTokens += request.usage.OutputTokens
		sum.CacheReadTokens += request.usage.CacheReadTokens
		sum.CacheWriteTokens += request.usage.CacheWriteTokens
		if price, ok := rates[request.model]; ok {
			sum.Priced = true
			sum.Cost += timeline.Cost(request.usage, price)
		}
	}
	return out
}
