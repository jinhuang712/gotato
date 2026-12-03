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
	h.mu.Lock()
	h.signInSeq[id]++
	seq := h.signInSeq[id]
	h.mu.Unlock()
	authorize, err := h.models.SignIn(h.ctx, id, func(err error) { h.signedIn(id, seq, err) })
	if err != nil {
		writeError(w, err)
		return
	}
	h.mu.Lock()
	// [CONCURRENCY] the sign-in may end before this line; its outcome is kept, and only its URL is added.
	s := h.signIns[id]
	if h.signInDone[id] != seq {
		s = contract.SignIn{State: contract.SignInPending}
	}
	s.URL = authorize
	if h.signInSeq[id] == seq {
		h.signIns[id] = s
	}
	h.mu.Unlock()
	writeJSON(w, http.StatusOK, s)
}

// signedIn keeps the outcome of the sign-in seq of a provider, and tells
// the Clients when it connected the provider.
func (h *Harness) signedIn(id string, seq int, err error) {
	h.mu.Lock()
	// [CONCURRENCY] an older sign-in, stopped by a newer one, does not overwrite the newer one's state.
	if seq != h.signInSeq[id] {
		h.mu.Unlock()
		return
	}
	h.signInDone[id] = seq
	s := h.signIns[id]
	s.State, s.Message = contract.SignInConnected, ""
	if err != nil {
		s.State, s.Message = contract.SignInFailed, err.Error()
	}
	h.signIns[id] = s
	h.mu.Unlock()
	if err == nil {
		h.hub.send(contract.NoticeCatalog)
	}
}

// signInState answers GET RouteProviderSignIn.
func (h *Harness) signInState(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	s, ok := h.signIns[r.PathValue("id")]
	h.mu.Unlock()
	if !ok {
		writeError(w, errNoSignInYet)
		return
	}
	writeJSON(w, http.StatusOK, s)
}
