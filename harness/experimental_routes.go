package harness

import (
	"net/http"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// ExperimentalService reads and updates the Daemon's experimental feature flags.
type ExperimentalService interface {
	Get() contract.ExperimentalState
	Set(patch contract.SetExperimental) (contract.ExperimentalState, error)
	EnabledRemember() bool
}

var errNoExperimental = models.ErrorOf(models.CodeInvalidArgument, "harness: this Daemon has no experimental feature store configured")

func (h *Harness) getExperimental(w http.ResponseWriter, _ *http.Request) {
	if h.cfg.Experimental == nil {
		writeJSON(w, http.StatusOK, contract.ExperimentalState{})
		return
	}
	writeJSON(w, http.StatusOK, h.cfg.Experimental.Get())
}

func (h *Harness) setExperimental(w http.ResponseWriter, r *http.Request) {
	if h.cfg.Experimental == nil {
		writeError(w, errNoExperimental)
		return
	}
	var patch contract.SetExperimental
	if !decode(w, r, &patch) {
		return
	}
	state, err := h.cfg.Experimental.Set(patch)
	if err != nil {
		writeError(w, models.ErrorOf(models.CodeInvalidArgument, err.Error()))
		return
	}
	h.hub.send(contract.NoticeExperimental)
	writeJSON(w, http.StatusOK, state)
}
