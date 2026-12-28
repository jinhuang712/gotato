package harness

import (
	"context"
	"net/http"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

// ForwardConfig configures HTTP forwarding to another live Instance's
// advertised Address (from Liveness) when a request reaches an Instance that
// is not currently writing the Session.
type ForwardConfig struct {
	// Allow reports whether a writer's advertised Address may be dialed.
	// Nil forwards nowhere; requests for a Session running on another live
	// Instance are answered 409 not_writer with Gotato-Writer set.
	Allow func(address string) bool
	// Client dials allowed peer addresses for non-streaming requests. A copy
	// with redirects disabled is used; nil creates a default client with a
	// 30-second timeout. Streaming forwards reuse its Transport with no
	// request timeout so long SSE streams stay open.
	Client *http.Client
}

// routeKind is what a route does to the Session it names, which decides how a
// request goes when the Session does not run here.
type routeKind uint8

const (
	// routeReads changes nothing of the Session, so the store can answer for a
	// writer that cannot be asked.
	routeReads routeKind = iota
	// routeRuntime changes the Session through the runtime alone, which refuses
	// it by itself while another Instance writes the Session.
	routeRuntime
	// routeChanges changes something of the Harness beside the runtime.
	routeChanges
	// routeMessage is routeChanges with a message and its files in the body.
	routeMessage
	// routeDeletes deletes the Session.
	routeDeletes
)

// bodyLimit is the largest body that a request of the kind may have.
func (k routeKind) bodyLimit() int64 {
	if k == routeMessage {
		return maxMessageBody
	}
	return contract.MaxBodyBytes
}

// whereItRuns serves a request for a Session where the Session runs: next when
// that is here or nowhere.
func (h *Harness) whereItRuns(kind routeKind, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if to := h.deskPlace(r); !to.isHere() && h.servedAt(w, r, to, kind) {
			return
		}
		if !h.servedByWriter(w, r, kind) {
			next(w, r)
		}
	}
}

// servedAt sends the request on and passes the answer on. It reports false
// when nobody listens there.
func (h *Harness) servedAt(w http.ResponseWriter, r *http.Request, to place, kind routeKind) bool {
	asked := time.Now()
	answer, handled := sendOn(w, r, to, kind.bodyLimit())
	if answer == nil {
		return handled
	}
	defer func() { _ = answer.Body.Close() }()
	passOn(w, answer)
	if kind == routeDeletes && answer.StatusCode/100 == 2 {
		h.forgetDeleted(r.PathValue("id"), asked)
	}
	if r.Method != http.MethodGet {
		// Who changed the Session told its own Clients.
		h.hub.send(contract.NoticeSessions)
	}
	return true
}

// servedByWriter serves the request at the Instance that writes the Session, or
// refuses it when that one is not to be reached and the request may not go on
// here. It reports false when the request is to be served here.
func (h *Harness) servedByWriter(w http.ResponseWriter, r *http.Request, kind routeKind) bool {
	if isForwarded(r) {
		return false
	}
	writer, held, err := h.remoteWriter(r.Context(), r.PathValue("id"))
	switch {
	case err != nil && kind != routeReads:
		// [OWNERSHIP] another Instance may write the Session, and this one is not to change it beside that.
		WriteError(w, unknown(r.Context(), "who writes the session", err))
		return true
	case !held:
		// A request that only reads is answered from the store, also while the writer is unknown.
		return false
	case h.canForward(writer.address):
		if h.servedAt(w, r, h.writerPlace(writer.address), kind) {
			return true
		}
		// [DATA-LOSS] a refused dial does not prove that the Instance is gone, and its Claim holds.
		if kind == routeReads {
			return false
		}
	case kind == routeReads || kind == routeRuntime:
		return false
	}
	// [DATA-LOSS] the Harness changes something of its own, such as the schedules of a Session it deletes, before the runtime can refuse.
	writeNotWriter(w, writer.address)
	return true
}

// forwards reports whether requests may go to another Instance at all.
func (h *Harness) forwards() bool {
	return h.cfg.Forward != nil && h.cfg.Forward.Allow != nil
}

// canForward reports whether a request may go to the Instance at address.
func (h *Harness) canForward(address string) bool {
	return address != "" && h.forwards() && h.cfg.Forward.Allow(address)
}

// writerPlace is the Instance at address, which canForward allows.
func (h *Harness) writerPlace(address string) place {
	return place{address: address, client: h.forwardClient}
}

// remoteWriter is writerElsewhere for a Session of a request. It asks nothing
// when this Instance runs the Session or shares its store with no other.
func (h *Harness) remoteWriter(ctx context.Context, id string) (writer writerInfo, held bool, err error) {
	if h.isAdmitted(id) || !h.shared {
		return writerInfo{}, false, nil
	}
	return h.writerElsewhere(ctx, id)
}

// remoteWriterAddress is the address of the Instance that holds the Session id
// and may be forwarded to, or "" with none. It fails when that is not known.
func (h *Harness) remoteWriterAddress(ctx context.Context, id string) (string, error) {
	writer, held, err := h.remoteWriter(ctx, id)
	if err != nil || !held || !h.canForward(writer.address) {
		return "", err
	}
	return writer.address, nil
}

// writeNotWriter answers 409 not_writer as the runtime's HTTP API does.
func writeNotWriter(w http.ResponseWriter, address string) {
	WriteError(w, notWriter(address, "another instance is writing this session"))
}

// notWriter refuses a request that the Instance at address has to serve, for why.
func notWriter(address, why string) *models.RuntimeError {
	return &models.RuntimeError{
		Code: host.CodeNotWriter, Message: why, NotRun: true, Retryable: true,
		// [CONTRACT] host.WriterOf reads the address of the writer here.
		Details: map[string]string{"writer": address},
	}
}
