package harness

import (
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/jinhuang712/gotato/apps/desktop/contract"
	"github.com/jinhuang712/gotato/apps/desktop/harness/catalog"
	"github.com/jinhuang712/gotato/apps/desktop/harness/provider"
	"github.com/jinhuang712/gotato/gotato"
)

// The routes of this file change the person's key file and models file.
//
// [SECURITY] they are guarded by the Daemon's socket, which is the person's own (mode 0600): only the person's programs reach them.

// errNoProvider answers a route of a provider that does not exist.
var errNoProvider = gotato.ErrorOf(gotato.CodeNotFound, "harness: no such provider")

// errNoConfigDir refuses a change when the Daemon reads no configuration
// directory.
var errNoConfigDir = gotato.ErrorOf(gotato.CodeInvalidArgument, "harness: the Daemon has no configuration directory")

// providerModels answers GET RouteProvider.
func (h *Harness) providerModels(w http.ResponseWriter, r *http.Request) {
	s := h.setup(r.PathValue("id"))
	a, ok := s.Account(r.PathValue("id"))
	if !ok {
		writeError(w, errNoProvider)
		return
	}
	answer := contract.ProviderModels{Provider: a.Info(), Models: []contract.ShownModel{}, DefaultModel: s.Default.Model}
	for _, m := range a.All() {
		answer.Models = append(answer.Models, contract.ShownModel{ModelInfo: m, Shown: s.Shows(m.ID)})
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
	h.changeKey(w, r, func(variable string) error { return provider.SetKey(h.cfg.GlobalDir, variable, body.Value) })
}

// removeKey answers DELETE RouteProviderKey.
func (h *Harness) removeKey(w http.ResponseWriter, r *http.Request) {
	h.changeKey(w, r, func(variable string) error { return provider.RemoveKey(h.cfg.GlobalDir, variable) })
}

// changeKey runs change on the key variable of the provider the request
// names, and answers.
func (h *Harness) changeKey(w http.ResponseWriter, r *http.Request, change func(variable string) error) {
	a, ok := h.setup().Account(r.PathValue("id"))
	if !ok {
		writeError(w, errNoProvider)
		return
	}
	if a.KeyVariable() == "" {
		writeError(w, gotato.ErrorOf(gotato.CodeInvalidArgument, "harness: the provider names no variable for its key"))
		return
	}
	h.changed(w, change(a.KeyVariable()))
}

// showModel answers POST RouteShowModel.
func (h *Harness) showModel(w http.ResponseWriter, r *http.Request) {
	var body contract.ShowModel
	if !decode(w, r, &body) {
		return
	}
	h.changed(w, h.setup(providerOf(body.Model)).ShowModel(h.cfg.GlobalDir, body))
}

// setDefault answers POST RouteDefaultModel.
func (h *Harness) setDefault(w http.ResponseWriter, r *http.Request) {
	var body contract.SetDefault
	if !decode(w, r, &body) {
		return
	}
	h.changed(w, h.setup(providerOf(body.Model)).SetDefault(h.cfg.GlobalDir, body.Model))
}

// addProvider answers POST RouteProviders.
func (h *Harness) addProvider(w http.ResponseWriter, r *http.Request) {
	var body contract.NewProvider
	if !decode(w, r, &body) {
		return
	}
	id, entry, err := h.entryOf(body)
	if err == nil {
		err = provider.AddProvider(h.cfg.GlobalDir, id, entry)
	}
	if err != nil {
		writeError(w, failureOf(err))
		return
	}
	h.hub.send(contract.NoticeCatalog)
	a, _ := h.setup().Account(id)
	writeJSON(w, http.StatusCreated, a.Info())
}

// entryOf is the ID and the models file's entry of a new provider: the
// catalog's, or one of the person's own.
func (h *Harness) entryOf(p contract.NewProvider) (string, provider.Entry, error) {
	if p.Name == "" {
		c, _ := h.catalog.Lean(nil)
		if _, ok := c.Providers[p.ID]; !ok {
			return "", provider.Entry{}, errNoProvider
		}
		return p.ID, provider.Entry{}, nil
	}
	id := slug(p.Name)
	if err := h.checkOwn(id, p); err != nil {
		return "", provider.Entry{}, err
	}
	entry := provider.Entry{Key: p.KeyVariable}
	entry.Name, entry.Wire, entry.Endpoint = p.Name, catalog.Wire(p.Wire), p.Endpoint
	entry.Models = map[string]catalog.Model{}
	for _, name := range p.Models {
		if name = strings.TrimSpace(name); name != "" {
			entry.Models[name] = catalog.Model{}
		}
	}
	return id, entry, nil
}

// checkOwn refuses a provider of the person's own that cannot be added
// under id: one with no name, a name taken, an unknown wire or an endpoint
// that is not a web address.
func (h *Harness) checkOwn(id string, p contract.NewProvider) error {
	if id == "" {
		return invalid("the name has no letter or digit")
	}
	if _, taken := h.setup().Account(id); taken {
		return invalid("a provider of that name exists")
	}
	if !catalog.Wire(p.Wire).Known() {
		return invalid("the wire is not one of the three")
	}
	u, err := url.Parse(p.Endpoint)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return invalid("the endpoint is not a web address")
	}
	return nil
}

// slug is a provider's ID made from its name: lower case, with a dash for
// each run of other characters.
func slug(name string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(name) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			b.WriteRune(r)
			dash = false
			continue
		}
		dash = true
	}
	return b.String()
}

// invalid is the error of a request the Daemon refuses.
func invalid(why string) error {
	return gotato.ErrorOf(gotato.CodeInvalidArgument, "harness: "+why)
}

// changed answers a change of the person's files, and tells the Clients the
// configuration changed when it did.
func (h *Harness) changed(w http.ResponseWriter, err error) {
	if err != nil {
		writeError(w, failureOf(err))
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

// failureOf is the runtime error of a failed change: a change the writers
// refuse is the caller's, and its words name no key.
func failureOf(err error) error {
	if errors.Is(err, provider.ErrInvalid) {
		return gotato.ErrorOf(gotato.CodeInvalidArgument, err.Error())
	}
	return err
}
