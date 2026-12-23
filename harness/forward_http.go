package harness

import (
	"bytes"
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

// peerSilent is the message of a request whose Session runs in another Daemon
// that took the request and gave no answer.
const peerSilent = "harness: the Daemon that runs this conversation does not answer"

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

func (h *Harness) forwardRemoteHTTP(w http.ResponseWriter, r *http.Request, address string) bool {
	resp, handled := h.dialForwardHTTP(w, r, address, forwardRPC)
	if handled {
		if resp != nil {
			h.relayForwarded(w, r, resp)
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

// relayForwarded answers r with resp, what the Session's own Daemon answered,
// and notes here what r changed there.
func (h *Harness) relayForwarded(w http.ResponseWriter, r *http.Request, resp *http.Response) {
	defer func() { _ = resp.Body.Close() }()
	relayResponse(w, resp)
	if isSessionDelete(r) && resp.StatusCode >= http.StatusOK && resp.StatusCode < http.StatusMultipleChoices {
		h.forget(r.PathValue("id"))
	}
	if r.Method != http.MethodGet {
		h.hub.send(contract.NoticeSessions)
	}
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
