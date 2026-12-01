package harness

import (
	"net/http"

	"github.com/jinhuang712/gotato/apps/desktop/contract"
	"github.com/jinhuang712/gotato/models"
)

// The routes of this file change the person's key file and models file.
//
// [SECURITY] they are guarded by the Daemon's socket, which is the person's own (mode 0600): only the person's programs reach them.

// errNoProvider answers a route of a provider that does not exist.
var errNoProvider = models.ErrorOf(models.CodeNotFound, "harness: no such provider")

// errNoConfigDir refuses a change when the Daemon reads no configuration
// directory.
var errNoConfigDir = models.ErrorOf(models.CodeInvalidArgument, "harness: the Daemon has no configuration directory")

// providerModels answers GET RouteProvider.
func (h *Harness) providerModels(w http.ResponseWriter, r *http.Request) {
	answer, ok := h.models.Provider(r.PathValue("id"))
	if !ok {
		writeError(w, errNoProvider)
		return
	}
	writeJSON(w, http.StatusOK, answer)
}

// setKey answers POST RouteProviderKey. The key is written to the key file
// and nowhere else: not to an answer, not to the log.
func (h *Harness) setKey(w http.ResponseWriter, r *http.Request) {
	var body contract.SetKey
	if !decode(w, r, &body) {
		return
	}
	h.changeKey(w, r, func(variable string) error { return h.models.SetKey(variable, body.Value) })
}

// removeKey answers DELETE RouteProviderKey.
func (h *Harness) removeKey(w http.ResponseWriter, r *http.Request) {
	h.changeKey(w, r, func(variable string) error { return h.models.RemoveKey(variable) })
}

// changeKey runs change on the key variable of the provider the request
// names, and answers.
func (h *Harness) changeKey(w http.ResponseWriter, r *http.Request, change func(variable string) error) {
	p, ok := h.models.Provider(r.PathValue("id"))
	if !ok {
		writeError(w, errNoProvider)
		return
	}
	if p.Provider.KeyVariable == "" {
		writeError(w, models.ErrorOf(models.CodeInvalidArgument, "harness: the provider names no variable for its key"))
		return
	}
	h.changed(w, change(p.Provider.KeyVariable))
}

// showModel answers POST RouteShowModel.
func (h *Harness) showModel(w http.ResponseWriter, r *http.Request) {
	var body contract.ShowModel
	if !decode(w, r, &body) {
		return
	}
	h.changed(w, h.models.ShowModel(body))
}

// setDefault answers POST RouteDefaultModel.
func (h *Harness) setDefault(w http.ResponseWriter, r *http.Request) {
	var body contract.SetDefault
	if !decode(w, r, &body) {
		return
	}
	h.changed(w, h.models.SetDefault(body.Model))
}

// addProvider answers POST RouteProviders.
func (h *Harness) addProvider(w http.ResponseWriter, r *http.Request) {
	var body contract.NewProvider
	if !decode(w, r, &body) {
		return
	}
	info, err := h.models.AddProvider(body)
	if err != nil {
		writeError(w, err)
		return
	}
	h.hub.send(contract.NoticeCatalog)
	writeJSON(w, http.StatusCreated, info)
}

// changed answers a change of the person's files, and tells the Clients the
// configuration changed when it did.
func (h *Harness) changed(w http.ResponseWriter, err error) {
	if err != nil {
		writeError(w, err)
		return
	}
	h.hub.send(contract.NoticeCatalog)
	w.WriteHeader(http.StatusNoContent)
}

// writesConfig serves a route that changes the person's files only when
// the Daemon reads a configuration directory.
func (h *Harness) writesConfig(route http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// [DATA-LOSS] with no directory a file would be written where the Daemon happens to run.
		if h.cfg.GlobalDir == "" {
			writeError(w, errNoConfigDir)
			return
		}
		route(w, r)
	}
}
