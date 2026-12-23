package harness

import (
	"net/http"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// errNoSignInYet answers the state of a sign-in that was never started.
var errNoSignInYet = models.ErrorOf(models.CodeNotFound, "harness: no sign-in of this provider was started")

// signIn answers POST RouteProviderSignIn: it starts the sign-in, which
// goes on until the Daemon ends, and answers its URL at once.
func (h *Harness) signIn(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	seq := h.signIns.start(id)
	authorize, err := h.models.SignIn(h.ctx, id, func(err error) { h.signedIn(id, seq, err) })
	if err != nil {
		h.signIns.notOpened(id)
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, h.signIns.opened(id, seq, authorize))
}

// signedIn keeps the outcome of the sign-in seq of a provider, and tells
// the Clients when it connected the provider.
func (h *Harness) signedIn(id string, seq int, err error) {
	if h.signIns.end(id, seq, err) && err == nil {
		h.hub.send(contract.NoticeCatalog)
	}
}

// signInState answers GET RouteProviderSignIn.
func (h *Harness) signInState(w http.ResponseWriter, r *http.Request) {
	s, ok := h.signIns.state(r.PathValue("id"))
	if !ok {
		writeError(w, errNoSignInYet)
		return
	}
	writeJSON(w, http.StatusOK, s)
}
