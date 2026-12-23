package harness

import (
	"cmp"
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

// helperWork is the requests of a helper as it was updated last.
type helperWork struct {
	updated  time.Time
	requests []helperRequest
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
		writeError(w, err)
		return
	}
	infos, err := h.helpersUnder(r.Context(), id)
	if err != nil {
		writeError(w, err)
		return
	}
	list := contract.HelperList{Helpers: make([]contract.Helper, 0, len(infos))}
	rates := h.ratesByModel()
	for _, info := range infos {
		requests, err := h.requestsOf(r.Context(), info)
		if isNotFound(err) {
			continue
		}
		if err != nil {
			writeError(w, err)
			return
		}
		facts := h.sessions.view(info.ID, h.factsOfInfo(info))
		list.Helpers = append(list.Helpers, contract.Helper{
			SessionInfo: h.sessionInfo(r.Context(), info, facts, nil),
			Usage:       usageByModel(requests, rates),
		})
	}
	writeJSON(w, http.StatusOK, list)
}

// helpersUnder lists the helpers a Session spawned and those they spawned, the
// oldest first. A detached Session is a conversation of its own, so neither it
// nor what it spawned is among them.
func (h *Harness) helpersUnder(ctx context.Context, id string) ([]record.Info, error) {
	children := map[string][]record.Info{}
	h.forEachSession(ctx, func(info record.Info) {
		if parent := info.Metadata[contract.SessionParent]; parent != "" && isHelperMode(info.Metadata[contract.SessionSpawnMode]) {
			children[parent] = append(children[parent], info)
		}
	})
	if err := ctx.Err(); err != nil {
		return nil, err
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

// requestsOf is what each request of a helper used, read again only once the
// helper changed.
func (h *Harness) requestsOf(ctx context.Context, info record.Info) ([]helperRequest, error) {
	h.helped.mu.Lock()
	defer h.helped.mu.Unlock()
	if work, ok := h.helped.sessions[info.ID]; ok && work.updated.Equal(info.UpdatedAt) {
		return work.requests, nil
	}
	events, err := h.runner.Events(ctx, info.ID)
	if err != nil {
		return nil, err
	}
	requests := h.readRequests(events)
	if h.helped.sessions == nil || len(h.helped.sessions) >= helperReadMost {
		// [LIVENESS] what was read is dropped at a bound, so a long-lived Daemon does not keep every helper it ever showed.
		h.helped.sessions = map[string]helperWork{}
	}
	h.helped.sessions[info.ID] = helperWork{updated: info.UpdatedAt, requests: requests}
	return requests, nil
}

// readRequests folds a helper's Events into its requests, a compaction's too,
// each with the model its Run was given: a provider may answer under another
// name, which the catalog has no price for.
func (h *Harness) readRequests(events []core.Event) []helperRequest {
	state := timeline.New()
	agent, given := "", map[models.RunID]string{}
	for _, event := range events {
		state.Apply(event)
		switch e := event.(type) {
		case core.SessionCreated:
			agent = cmp.Or(e.Metadata[agentKey], agent)
		case core.MetadataChanged:
			if e.Key == agentKey {
				agent = e.Value
			}
		case core.RunStarted:
			given[e.RunID] = agent
		}
	}
	var out []helperRequest
	for _, request := range state.Requests() {
		if request.Usage == (models.Usage{}) {
			continue
		}
		model := request.Model
		if name := cmp.Or(given[request.Run], agent); name != "" {
			model = h.modelOfProfile(name)
		}
		out = append(out, helperRequest{model: model, usage: request.Usage})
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
