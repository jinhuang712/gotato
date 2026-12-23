package http

import (
	"bytes"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

// defaultForwardTimeout is the timeout of the client WithForwarding makes for a
// nil client.
const defaultForwardTimeout = 30 * time.Second

// forwarding sends a request on to the Instance that writes the Run it is for.
type forwarding struct {
	client *http.Client
	// allow says which addresses a request may be sent to; nil allows none.
	allow func(address string) bool
}

// newForwarding returns a forwarding over a copy of client that follows no
// redirect.
func newForwarding(client *http.Client, allow func(address string) bool) *forwarding {
	if client == nil {
		client = &http.Client{Timeout: defaultForwardTimeout}
	}
	own := *client
	// [SECURITY] a writer cannot send the caller's credentials on to an address the service did not allow.
	own.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &forwarding{client: &own, allow: allow}
}

// onWriter wraps a route that acts on the Run in flight, which another Instance
// may write. With forwarding on, a request that next refuses as not_writer is
// sent to the writer, and the writer's answer is relayed.
func (h *Handler) onWriter(next route) route {
	if h.forwarding == nil {
		return next
	}
	return func(w http.ResponseWriter, r *http.Request) error {
		body, err := h.readBody(w, r)
		if err != nil {
			return err
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		err = next(w, r)
		address, ok := host.WriterOf(err)
		if !ok || !h.forwarding.allows(r, address) {
			return err
		}
		return h.forwarding.send(w, r, address, body)
	}
}

// allows reports whether the request may be sent on to address: it was not
// forwarded before, and the address is one the service allows and an http(s)
// URL.
func (f *forwarding) allows(r *http.Request, address string) bool {
	// [LIVENESS] two Instances that each take the other for the writer do not send a request back and forth.
	if r.Header.Get(ForwardedHeader) != "" {
		return false
	}
	// [SECURITY] the address is read from the store, so a request goes only where the service allows.
	if address == "" || f.allow == nil || !f.allow(address) {
		return false
	}
	base, err := url.Parse(address)
	return err == nil && (base.Scheme == "http" || base.Scheme == "https") && base.Host != ""
}

// send sends the request to address as it came and relays the answer. It
// returns an error when no answer came.
func (f *forwarding) send(w http.ResponseWriter, r *http.Request, address string, body []byte) error {
	target := strings.TrimRight(address, "/") + r.URL.RequestURI()
	request, err := http.NewRequestWithContext(r.Context(), r.Method, target, bytes.NewReader(body))
	if err != nil {
		return forwardFailed(err)
	}
	copyEndToEnd(request.Header, r.Header)
	request.Header.Del("Content-Length")
	request.Header.Set(ForwardedHeader, "true")
	response, err := f.client.Do(request)
	if err != nil {
		return forwardFailed(err)
	}
	defer func() { _ = response.Body.Close() }()
	copyEndToEnd(w.Header(), response.Header)
	w.WriteHeader(response.StatusCode)
	// The status is sent, so a relay that breaks can be told in no other way
	// than by its end.
	_, _ = io.Copy(w, response.Body)
	return nil
}

// forwardFailed is the error of a forward that brought no answer. The request
// may have reached the writer, so it is not marked not run.
func forwardFailed(cause error) error {
	err := models.ErrorOf(codeForwardFailed, "forwarding to the writer: "+cause.Error())
	err.Cause = cause
	return err
}

// hopByHop are the headers that belong to one connection, besides the ones a
// Connection header names (RFC 9110, section 7.6.1).
var hopByHop = []string{
	"Connection", "Proxy-Connection", "Keep-Alive", "Proxy-Authenticate", "Proxy-Authorization",
	"Te", "Trailer", "Transfer-Encoding", "Upgrade",
}

// copyEndToEnd adds the headers of src to dst, except the hop-by-hop ones. It
// adds, so a header already on dst is kept.
func copyEndToEnd(dst, src http.Header) {
	// [CONTRACT] a header of one connection sent on to another would corrupt its framing (RFC 9110, section 7.6.1).
	skip := map[string]bool{}
	for _, name := range hopByHop {
		skip[name] = true
	}
	for _, value := range src.Values("Connection") {
		for name := range strings.SplitSeq(value, ",") {
			skip[http.CanonicalHeaderKey(strings.TrimSpace(name))] = true
		}
	}
	for name, values := range src {
		if skip[http.CanonicalHeaderKey(name)] {
			continue
		}
		for _, value := range values {
			dst.Add(name, value)
		}
	}
}
