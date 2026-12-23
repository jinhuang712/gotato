package harness

import (
	"net/http"

	"github.com/jinhuang712/gotato/harness/contract"
)

// getExperimental answers GET RouteExperimental.
func (h *Harness) getExperimental(w http.ResponseWriter, _ *http.Request) {
	if h.cfg.Experimental == nil {
		WriteJSON(w, http.StatusOK, contract.ExperimentalState{})
		return
	}
	WriteJSON(w, http.StatusOK, h.cfg.Experimental.Get())
}

// setExperimental answers POST RouteExperimental.
func (h *Harness) setExperimental(w http.ResponseWriter, r *http.Request) {
	if h.cfg.Experimental == nil {
		WriteError(w, errNoExperimental)
		return
	}
	var patch contract.SetExperimental
	if !DecodeJSON(w, r, &patch) {
		return
	}
	state, err := h.cfg.Experimental.Set(patch)
	if err != nil {
		WriteError(w, err)
		return
	}
	h.hub.send(contract.NoticeExperimental)
	WriteJSON(w, http.StatusOK, state)
}
