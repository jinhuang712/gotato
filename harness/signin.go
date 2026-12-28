package harness

import (
	"net/http"

	"github.com/jinhuang712/gotato/harness/contract"
)

// signIn answers POST RouteProviderSignIn: it starts the sign-in, which
// goes on until the Daemon ends, and answers its URL at once.
func (h *Harness) signIn(w http.ResponseWriter, r *http.Request) {
	s, err := h.openSignIn(r.PathValue("id"))
	if err != nil {
		WriteError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, s)
}

// openSignIn starts a sign-in with the provider id, and returns it as it stands
// once it opened.
func (h *Harness) openSignIn(id string) (contract.SignIn, error) {
	// [CONCURRENCY] the sign-in that opens last stops the others, so it is the one numbered last.
	defer h.signIns.opening.Lock(id)()
	seq := h.signIns.start(id)
	authorize, err := h.models.SignIn(h.ctx, id, func(err error) { h.signedIn(id, seq, err) })
	if err != nil {
		h.signIns.notOpened(id)
		return contract.SignIn{}, err
	}
	return h.signIns.opened(id, seq, authorize), nil
}

// signedIn keeps the outcome of the sign-in seq of a provider, and tells
// the Clients when it connected the provider.
func (h *Harness) signedIn(id string, seq int, err error) {
	if h.signIns.end(id, seq, err) && err == nil {
		h.tellCatalog()
	}
}

// signInState answers GET RouteProviderSignIn.
func (h *Harness) signInState(w http.ResponseWriter, r *http.Request) {
	s, ok := h.signIns.state(r.PathValue("id"))
	if !ok {
		WriteError(w, errNoSignInYet)
		return
	}
	WriteJSON(w, http.StatusOK, s)
}
