package harness

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	httpapi "github.com/jinhuang712/gotato/adapters/http"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

const (
	// defaultForwardTimeout bounds non-streaming HTTP forwarding and response
	// header waits when ForwardConfig.Client is nil.
	defaultForwardTimeout = 30 * time.Second
	// forwardIdleConnsPerHost sizes the per-peer connection pool on the
	// default forwarding transport.
	forwardIdleConnsPerHost = 64
	// forwardIdleTimeout bounds how long idle forwarded connections remain open.
	forwardIdleTimeout = 90 * time.Second
	// codeBodyTooLarge matches adapters/http for 413 responses.
	codeBodyTooLarge = "body_too_large"
	// codeForwardFailed matches adapters/http for 502 forwarding failures.
	codeForwardFailed = "forward_failed"
)

func newForwardTransport() *http.Transport {
	base, ok := http.DefaultTransport.(*http.Transport)
	var tr *http.Transport
	if ok {
		tr = base.Clone()
	} else {
		tr = &http.Transport{}
	}
	tr.MaxIdleConnsPerHost = forwardIdleConnsPerHost
	tr.IdleConnTimeout = forwardIdleTimeout
	tr.ResponseHeaderTimeout = defaultForwardTimeout
	return tr
}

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

func (h *Harness) forwardRemoteHTTP(w http.ResponseWriter, r *http.Request, address string) bool {
	resp, handled := h.dialForwardHTTP(w, r, address, forwardRPC)
	if handled {
		if resp != nil {
			defer func() { _ = resp.Body.Close() }()
			relayResponse(w, resp)
			if isSessionDelete(r) && resp.StatusCode >= http.StatusOK && resp.StatusCode < http.StatusMultipleChoices {
				h.forget(r.PathValue("id"))
			}
			if r.Method != http.MethodGet {
				h.hub.send(contract.NoticeSessions)
			}
		}
		return true
	}
	// [DATA-LOSS] a refused TCP dial never proves a live remote Claim is abandoned.
	if isRemoteMutation(r) {
		writeNotWriter(w, address)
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

type forwardMode uint8

const (
	forwardRPC forwardMode = iota
	forwardStream
)

// forwardHTTPClient returns an HTTP client for forwarding with redirects disabled.
func (h *Harness) forwardHTTPClient(mode forwardMode) *http.Client {
	var base http.Client
	if h.cfg.Forward != nil && h.cfg.Forward.Client != nil {
		base = *h.cfg.Forward.Client
	} else if h.forwardTransport != nil {
		base.Transport = h.forwardTransport
	}
	if mode == forwardStream {
		base.Timeout = 0
	} else if base.Timeout == 0 {
		base.Timeout = defaultForwardTimeout
	}
	base.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &base
}

// dialForwardHTTP forwards r to address over HTTP and returns the response to
// relay. It returns (nil, false) with r.Body restored when the peer refused
// the TCP connection, or (nil, true) when it already wrote an error answer.
func (h *Harness) dialForwardHTTP(w http.ResponseWriter, r *http.Request, address string, mode forwardMode) (*http.Response, bool) {
	body, ok := readForwardBody(w, r)
	if !ok {
		return nil, true
	}
	target := strings.TrimRight(address, "/") + r.URL.RequestURI()
	req, err := http.NewRequestWithContext(r.Context(), r.Method, target, bytes.NewReader(body))
	if err != nil {
		writeError(w, fmt.Errorf("harness: forward the request: %w", err))
		return nil, true
	}
	copyEndToEnd(req.Header, r.Header)
	req.Header.Del("Content-Length")
	req.Header.Set(httpapi.ForwardedHeader, "true")
	resp, err := h.forwardHTTPClient(mode).Do(req)
	if isGone(err) {
		r.Body = io.NopCloser(bytes.NewReader(body))
		return nil, false
	}
	if err != nil {
		// [FAILURE-CLASS] the writer may have acted on the request, so answer 502 without not_run.
		writeForwardFailed(w, err)
		return nil, true
	}
	if resp.StatusCode >= http.StatusMultipleChoices && resp.StatusCode < http.StatusBadRequest {
		_ = resp.Body.Close()
		writeForwardFailed(w, fmt.Errorf("peer %s answered redirect %d", address, resp.StatusCode))
		return nil, true
	}
	return resp, true
}

func bodyLimitFor(r *http.Request) int64 {
	if r.Method == http.MethodPost && (strings.HasSuffix(r.URL.Path, "/prompt") || strings.HasSuffix(r.URL.Path, "/messages")) {
		return maxMessageBody
	}
	return maxBody
}

func readForwardBody(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	if r.Body == nil || r.Method == http.MethodGet || r.Method == http.MethodHead {
		return nil, true
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, bodyLimitFor(r)))
	if err != nil {
		if _, tooLarge := errors.AsType[*http.MaxBytesError](err); tooLarge {
			writeJSON(w, http.StatusRequestEntityTooLarge, errorBody{
				Code:    codeBodyTooLarge,
				Message: "harness: request body too large",
			})
			return nil, false
		}
		writeError(w, models.ErrorOf(models.CodeInvalidArgument, "harness: the request body is wrong: "+err.Error()))
		return nil, false
	}
	return body, true
}

func writeForwardFailed(w http.ResponseWriter, err error) {
	log.Printf("harness: 502 forward_failed: %v", err)
	writeJSON(w, http.StatusBadGateway, errorBody{
		Code:    codeForwardFailed,
		Message: peerSilent,
	})
}

func hopByHopHeaders(src http.Header) map[string]bool {
	skip := map[string]bool{
		"Connection": true, "Proxy-Connection": true, "Keep-Alive": true,
		"Proxy-Authenticate": true, "Proxy-Authorization": true,
		"Te": true, "Trailer": true, "Transfer-Encoding": true, "Upgrade": true,
	}
	for _, value := range src.Values("Connection") {
		for token := range strings.SplitSeq(value, ",") {
			if name := strings.TrimSpace(token); name != "" {
				skip[http.CanonicalHeaderKey(name)] = true
			}
		}
	}
	return skip
}

// copyEndToEnd adds end-to-end headers from src to dst, skipping hop-by-hop
// headers and any headers named in Connection (RFC 9110, section 7.6.1).
func copyEndToEnd(dst, src http.Header) {
	skip := hopByHopHeaders(src)
	for name, values := range src {
		if skip[http.CanonicalHeaderKey(name)] {
			continue
		}
		for _, value := range values {
			dst.Add(name, value)
		}
	}
}

// relayResponse copies end-to-end headers, status, and body/SSE frames.
func relayResponse(w http.ResponseWriter, resp *http.Response) {
	copyEndToEnd(w.Header(), resp.Header)
	w.WriteHeader(resp.StatusCode)
	if strings.HasPrefix(resp.Header.Get("Content-Type"), eventStream) {
		passFrames(w, resp.Body)
		return
	}
	_, _ = io.Copy(w, resp.Body)
}

// streamPollInterval returns how often an open remote stream checks whether
// the Session's writer moved. A negative StreamPoll disables polling (0).
func (h *Harness) streamPollInterval() time.Duration {
	if h.cfg.StreamPoll < 0 {
		return 0
	}
	if h.cfg.StreamPoll > 0 {
		return h.cfg.StreamPoll
	}
	return lookEvery
}

// watchRemote subscribes a stream viewer to the shared per-Session remote
// ownership poller, returning an unsubscribe callback.
func (h *Harness) watchRemote(id, source string, move context.CancelFunc) func() {
	if h.remoteWatch == nil {
		return func() {}
	}
	return h.remoteWatch.watch(id, source, move)
}

type streamTarget struct {
	id, socket, remote string
	move               context.CancelFunc
}

type streamOrigin uint8

const (
	streamLocal streamOrigin = iota
	streamForwarded
)

// following serves a Session's stream from the Instance that runs it, since
// only that one has a reply as it is written. When the Session moves or the
// proxy drains, the stream ends with a reconnect frame.
func (h *Harness) following(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !h.shouldFollowStream(r) {
			next.ServeHTTP(w, r)
			return
		}
		ctx, move := context.WithCancel(r.Context())
		defer move()
		defer context.AfterFunc(h.streamCtx, move)()
		target := h.resolveStreamTarget(ctx, r, move)
		origin := h.serveFollowedStream(w, r.WithContext(ctx), target, next)
		h.writeStreamEndAdvice(w, r, ctx, origin)
	})
}

func (h *Harness) shouldFollowStream(r *http.Request) bool {
	return (h.cfg.Peers != nil || h.canForwardAny()) && !isForwarded(r) && h.streamCtx.Err() == nil
}

func (h *Harness) resolveStreamTarget(ctx context.Context, r *http.Request, move context.CancelFunc) streamTarget {
	id := r.PathValue("id")
	socket := h.elsewhere(r)
	remote := ""
	if socket == "" {
		remote = h.remoteWriterAddress(ctx, id)
	}
	return streamTarget{id: id, socket: socket, remote: remote, move: move}
}

func (h *Harness) writeStreamEndAdvice(w http.ResponseWriter, r *http.Request, ctx context.Context, origin streamOrigin) {
	if !strings.HasPrefix(w.Header().Get("Content-Type"), eventStream) {
		return
	}
	rc := http.NewResponseController(w)
	setWriteDeadline(rc, sseWriteTimeout)
	if h.streamCtx.Err() != nil {
		if origin == streamForwarded {
			_, _ = fmt.Fprint(w, "event: reconnect\ndata: {\"why\":\"draining\"}\n\n")
			_ = rc.Flush()
		}
		return
	}
	if ctx.Err() != nil && r.Context().Err() == nil {
		_, _ = fmt.Fprintf(w, "event: reconnect\ndata: {\"why\":%q}\n\n", contract.WhyMoved)
		_ = rc.Flush()
	}
}

func (h *Harness) serveFollowedStream(w http.ResponseWriter, r *http.Request, target streamTarget, next http.Handler) streamOrigin {
	if target.socket != "" && h.servePeerStream(w, r, target) {
		return streamForwarded
	}
	if target.remote != "" && h.serveRemoteStream(w, r, target) {
		return streamForwarded
	}
	defer h.registerPeerStream(target.id, "", target.move)()
	defer h.watchRemote(target.id, "", target.move)()
	next.ServeHTTP(w, r)
	return streamLocal
}

func (h *Harness) serveRemoteStream(w http.ResponseWriter, r *http.Request, target streamTarget) bool {
	resp, handled := h.dialForwardHTTP(w, r, target.remote, forwardStream)
	if !handled {
		return false
	}
	if resp != nil {
		defer func() { _ = resp.Body.Close() }()
		defer h.registerPeerStream(target.id, "", target.move)()
		defer h.watchRemote(target.id, target.remote, target.move)()
		relayResponse(w, resp)
	}
	return true
}
