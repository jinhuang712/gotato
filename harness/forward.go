package harness

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"maps"
	"net/http"
	"strings"
	"time"

	httpapi "github.com/jinhuang712/gotato/adapters/http"
	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

// defaultForwardTimeout bounds non-streaming HTTP forwarding when ForwardConfig.Client is nil.
const defaultForwardTimeout = 30 * time.Second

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
	writer, ok := h.remoteWriter(ctx, id)
	if !ok || !h.canForward(writer.address) {
		return ""
	}
	return writer.address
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
		if h.forwardHTTP(w, r, writer.address, forwardRPC) {
			if r.Method != http.MethodGet {
				h.hub.send(contract.NoticeSessions)
			}
			return true
		}
		return false
	}
	if needsWriterResponse(r) {
		writeNotWriter(w, writer.address)
		return true
	}
	return false
}

// needsWriterResponse reports whether a Harness-owned mutating route must
// answer 409 not_writer directly when another live Instance holds the Session
// and HTTP forwarding is disabled or disallowed.
func needsWriterResponse(r *http.Request) bool {
	if r.Method == http.MethodGet {
		return false
	}
	if !strings.HasPrefix(r.URL.Path, "/daemon/v1/") {
		return false
	}
	return !strings.HasSuffix(r.URL.Path, "/fork")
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
	}
	if mode == forwardStream {
		base.Timeout = 0
	} else if base.Timeout == 0 {
		base.Timeout = defaultForwardTimeout
	}
	base.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &base
}

// forwardHTTP forwards r to address over HTTP and relays its response. It
// returns false with r.Body restored when the peer refused the TCP connection.
func (h *Harness) forwardHTTP(w http.ResponseWriter, r *http.Request, address string, mode forwardMode) bool {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxMessageBody))
	if err != nil {
		writeError(w, models.ErrorOf(models.CodeInvalidArgument, "harness: the request body is wrong: "+err.Error()))
		return true
	}
	target := strings.TrimRight(address, "/") + r.URL.RequestURI()
	req, err := http.NewRequestWithContext(r.Context(), r.Method, target, bytes.NewReader(body))
	if err != nil {
		writeError(w, fmt.Errorf("harness: forward the request: %w", err))
		return true
	}
	req.Header = r.Header.Clone()
	req.Header.Set(httpapi.ForwardedHeader, "true")
	resp, err := h.forwardHTTPClient(mode).Do(req)
	if isGone(err) {
		r.Body = io.NopCloser(bytes.NewReader(body))
		return false
	}
	if err != nil {
		// [FAILURE-CLASS] the writer may have acted on the request, so answer 502 without not_run.
		writeJSON(w, http.StatusBadGateway, errorBody{
			Code:    string(host.CodeNotWriter),
			Message: peerSilent,
		})
		return true
	}
	defer func() { _ = resp.Body.Close() }()
	relayResponse(w, resp)
	return true
}

// relayResponse copies status, headers (excluding Connection), and body/SSE frames.
func relayResponse(w http.ResponseWriter, resp *http.Response) {
	maps.Copy(w.Header(), resp.Header)
	w.Header().Del("Connection")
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

// watchRemoteStream cancels an open SSE stream when the Session's remote
// writer address changes, prompting the Client to reconnect at the writer.
func (h *Harness) watchRemoteStream(ctx context.Context, id, source string, move context.CancelFunc) {
	interval := h.streamPollInterval()
	if interval <= 0 {
		return
	}
	tick := time.NewTicker(interval)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if h.remoteWriterAddress(ctx, id) != source {
				move()
				return
			}
		}
	}
}
