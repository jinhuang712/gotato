package harness

import (
	"context"
	"net/http"
	"strings"

	httpapi "github.com/jinhuang712/gotato/adapters/http"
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

// canForwardAny reports whether HTTP forwarding is enabled.
func (h *Harness) canForwardAny() bool {
	return h.cfg.Forward != nil && h.cfg.Forward.Allow != nil
}

// canForward reports whether address is permitted by ForwardConfig.Allow.
func (h *Harness) canForward(address string) bool {
	return address != "" && h.canForwardAny() && h.cfg.Forward.Allow(address)
}

// remoteWriter returns another live Instance currently holding id, or false
// when this Instance runs id or no remote Instance holds it.
func (h *Harness) remoteWriter(ctx context.Context, id string) (writerInfo, bool) {
	if id == "" || h.isRunning(id) || !h.multiInstance() {
		return writerInfo{}, false
	}
	return h.activeWriter(ctx, id)
}

// remoteWriterAddress returns the allowed HTTP address of another live
// Instance holding id, or "" when none is active or allowed.
func (h *Harness) remoteWriterAddress(ctx context.Context, id string) string {
	addr, _ := h.remoteWriterAddressStatus(ctx, id)
	return addr
}

// remoteWriterAddressStatus distinguishes a transient store/liveness failure
// from an absent or local writer so shared stream watchers back off instead of
// disconnecting viewers on transient errors.
func (h *Harness) remoteWriterAddressStatus(ctx context.Context, id string) (string, error) {
	if id == "" || h.isRunning(id) || !h.multiInstance() {
		return "", nil
	}
	writer, ok, err := h.activeWriterStatus(ctx, id, nil)
	if err != nil {
		if isNotFound(err) {
			return "", nil
		}
		return "", err
	}
	if !ok || !h.canForward(writer.address) {
		return "", nil
	}
	return writer.address, nil
}

// forwardRemote handles a non-streaming request for a Session currently held
// by another live remote Instance. It returns true when it wrote the answer.
func (h *Harness) forwardRemote(w http.ResponseWriter, r *http.Request) bool {
	if isForwarded(r) {
		return false
	}
	writer, ok := h.remoteWriter(r.Context(), r.PathValue("id"))
	if !ok {
		return false
	}
	if h.canForward(writer.address) {
		return h.forwardRemoteHTTP(w, r, writer.address)
	}
	if needsWriterResponse(r) {
		writeNotWriter(w, writer.address)
		return true
	}
	return false
}

// isSessionDelete reports whether r deletes a Session itself (and not a
// sub-resource such as withdrawing a queued message).
func isSessionDelete(r *http.Request) bool {
	if r.Method != http.MethodDelete {
		return false
	}
	rest, ok := strings.CutPrefix(r.URL.Path, sessionsPrefix)
	return ok && rest != "" && !strings.Contains(rest, "/")
}

// isRemoteMutation reports whether r mutates a Session and must not fall back
// locally when another live Instance holds the Session.
func isRemoteMutation(r *http.Request) bool {
	return r.Method != http.MethodGet && !strings.HasSuffix(r.URL.Path, "/fork")
}

// needsWriterResponse reports whether a mutating route on which the Harness
// changes something of its own must answer 409 not_writer directly when another
// live Instance holds the Session and HTTP forwarding is disabled or disallowed.
func needsWriterResponse(r *http.Request) bool {
	// [DATA-LOSS] deleting a Session is a runtime route, but the Harness removes the schedules and helpers of the Session before the runtime can refuse.
	return isSessionDelete(r) || isRemoteMutation(r) && strings.HasPrefix(r.URL.Path, "/daemon/v1/")
}

// writeNotWriter writes a 409 not_writer response matching adapters/http headers.
func writeNotWriter(w http.ResponseWriter, address string) {
	w.Header().Set(httpapi.NotRunHeader, "true")
	w.Header().Set(httpapi.RetryableHeader, "true")
	if address != "" {
		w.Header().Set(httpapi.WriterHeader, address)
	}
	writeJSON(w, http.StatusConflict, errorBody{
		Code:      string(host.CodeNotWriter),
		Message:   "harness: another instance is writing this session",
		NotRun:    true,
		Retryable: true,
		Writer:    address,
	})
}
