package harness

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/harness/softceiling"
	"github.com/jinhuang712/gotato/runtime/compaction"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/record"
)

// workRead is what the stored Sessions say of the person's work, by Session,
// so that a Session is read again only once it changed.
type workRead struct {
	mu       sync.Mutex
	sessions map[string]sessionWork
}

// sessionWork is the History of a Session as it was updated last.
type sessionWork struct {
	updated time.Time
	history softceiling.History
}

// softCeilings answers GET RouteSoftCeilings.
func (h *Harness) softCeilings(w http.ResponseWriter, r *http.Request) {
	var histories []softceiling.History
	var again softceiling.Reread
	suggest := r.URL.Query().Get("suggest") == "true"
	answer := contract.SoftCeilings{Models: []contract.SoftCeiling{}}
	if suggest {
		var err error
		if histories, err = h.histories(r.Context()); err != nil {
			writeError(w, err)
			return
		}
		again = softceiling.Measure(histories)
		answer.Compactions, answer.NeedsCompactions = again.Compactions, softceiling.NeedsCompactions
	}
	for _, info := range h.setup().Models {
		size, model, err := h.softCeilingOf(info)
		if err != nil {
			// A model that cannot be built runs nothing, so it has no size; the others do.
			continue
		}
		// [CONTRACT] a size the person states is theirs, so no other is suggested: weighed again from one they took, it would go down step by step. With no rates nothing says what a size costs.
		if suggest && !size.Stated && info.Rates != nil {
			size.Suggested = softceiling.Suggest(histories, again, model)
		}
		answer.Models = append(answer.Models, size)
	}
	writeJSON(w, http.StatusOK, answer)
}

// softCeilingOf is the soft ceiling in force for a model, and the model as a
// replay of the person's work needs it.
func (h *Harness) softCeilingOf(info contract.ModelInfo) (contract.SoftCeiling, softceiling.Model, error) {
	built, err := h.buildModel(info.ID, "")
	if err != nil {
		return contract.SoftCeiling{}, softceiling.Model{}, err
	}
	facts, stated := built.Config().Facts, h.models.SoftCeiling(info.ID)
	policy := host.CompactPolicyFor(compaction.CompactPolicy{SoftCeilingTokens: stated}, facts)
	model := softceiling.Model{
		ID: info.ID, Retention: facts.CacheRetention,
		CeilingTokens: policy.EffectiveCeilingTokens(), SoftCeilingTokens: max(policy.SoftCeilingTokens, 0),
	}
	if info.Rates != nil {
		model.Rates = *info.Rates
	}
	return contract.SoftCeiling{Model: info.ID, Tokens: model.SoftCeilingTokens, Stated: stated != 0}, model, nil
}

// histories are the Histories of the newest Sessions that grew large enough
// for a soft ceiling to matter. One that cannot be read is left out.
func (h *Harness) histories(ctx context.Context) ([]softceiling.History, error) {
	infos, err := h.newest(ctx)
	if err != nil {
		return nil, err
	}
	// [CONCURRENCY] one request reads the Sessions at a time, so two windows do not both hold them in memory.
	h.work.mu.Lock()
	defer h.work.mu.Unlock()
	read := make(map[string]sessionWork, len(infos))
	var out []softceiling.History
	for _, info := range infos {
		// A request sends at most what all of them sent, so this Session never held as much as the smallest size.
		if info.Usage.InputTokens < softceiling.LeastTokens {
			continue
		}
		work, err := h.workOf(ctx, info)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err != nil {
			continue
		}
		read[info.ID] = work
		out = append(out, work.history)
	}
	h.work.sessions = read
	return out, nil
}

// workOf is the work of one Session, read again only once it changed. The
// caller holds h.work.mu.
func (h *Harness) workOf(ctx context.Context, info record.Info) (sessionWork, error) {
	if work, ok := h.work.sessions[info.ID]; ok && work.updated.Equal(info.UpdatedAt) {
		return work, nil
	}
	events, err := h.runner.Events(ctx, info.ID)
	if err != nil {
		return sessionWork{}, err
	}
	return sessionWork{updated: info.UpdatedAt, history: softceiling.Read(events, agentKey, h.modelOfProfile)}, nil
}

// modelOfProfile is the whole ID of the model a profile name holds.
func (h *Harness) modelOfProfile(name string) string {
	model, _ := parseProfile(name)
	return h.shownModel(model)
}

// setSoftCeiling answers POST RouteSoftCeilings.
func (h *Harness) setSoftCeiling(w http.ResponseWriter, r *http.Request) {
	var body contract.SetSoftCeiling
	if !decode(w, r, &body) {
		return
	}
	h.changed(w, h.models.SetSoftCeiling(body))
}
